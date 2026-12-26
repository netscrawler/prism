// Package alert вычисляет события запусков и доставляет уведомления по правилам.
package alert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/metrics"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// RuleObjectType обозначает правило в API и аудите.
	RuleObjectType = "alert_rule"

	recovered       = "recovered"
	deliveryTimeout = 30 * time.Second
)

type (
	// Processor проверяет правила в транзакции и запускает доставку после коммита.
	Processor struct {
		pool db.TxBeginner
		send func(context.Context, models.Recipient, string) error
		log  *slog.Logger
		now  func() time.Time
	}

	alerts struct {
		title      string
		event      string
		recipients []models.Recipient
		suppressed int
		matched    bool
	}
)

// New создаёт обработчик правил уведомления.
func New(
	pool db.TxBeginner,
	send func(context.Context, models.Recipient, string) error,
	log *slog.Logger,
) *Processor {
	return &Processor{pool: pool, send: send, log: log, now: time.Now}
}

// Process обрабатывает записанный боевой запуск и сообщает о совпадении правил.
func (p *Processor) Process(ctx context.Context, run models.Run) (bool, error) {
	if run.Kind != models.RunKindCron && run.Kind != models.RunKindManual {
		return false, nil
	}

	checkRecovery := run.Status == models.RunStatusSkipped &&
		run.Reason != models.RunReasonDuplicate
	if !run.Status.IsFailure() && run.Status != models.RunStatusSuccess &&
		!checkRecovery {
		return false, nil
	}

	plan, err := p.prepare(ctx, run)
	if err != nil {
		return false, err
	}

	if plan.suppressed != 0 {
		metrics.AlertsSuppressed.WithLabelValues(plan.event).
			Add(float64(plan.suppressed))
	}

	if len(plan.recipients) != 0 {
		text := formatAlert(run, plan.title, plan.event)
		sendCtx := context.WithoutCancel(ctx)

		for _, recipient := range plan.recipients {
			go p.deliver(sendCtx, recipient, text, plan.event)
		}
	}

	return plan.matched, nil
}

func (p *Processor) prepare(
	ctx context.Context,
	run models.Run,
) (alerts, error) {
	var plan alerts

	err := db.ExecTx(ctx, p.pool, func(q *sqlcgen.Queries) error {
		// Строка отчёта сериализует историю даже до появления первого итога.
		report, err := q.LockAlertReport(ctx, sqlcgen.LockAlertReportParams{
			ReportID: pgtype.UUID{
				Bytes: run.ReportID,
				Valid: run.ReportID != uuid.Nil,
			},
			ReportName: run.ReportName,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("lock alert report: %w", err)
		}

		event := string(run.Status)
		skipped := run.Status == models.RunStatusSkipped

		if run.Status == models.RunStatusSuccess || skipped {
			previous, readErr := q.GetAlertPreviousOutcome(ctx, report.ID)
			if readErr != nil && !errors.Is(readErr, pgx.ErrNoRows) {
				return fmt.Errorf("read previous alert outcome: %w", readErr)
			}

			event = ""
			if models.RunStatus(previous).IsFailure() {
				event = recovered
			}
		}

		if !skipped {
			if saveErr := q.SaveAlertOutcome(
				ctx,
				sqlcgen.SaveAlertOutcomeParams{
					ReportID: report.ID,
					Outcome:  string(run.Status),
				},
			); saveErr != nil {
				return fmt.Errorf("save alert outcome: %w", saveErr)
			}
		}

		if event == "" {
			return nil
		}

		plan, err = selectAlerts(ctx, q, report, event, p.now(), skipped)

		return err
	})

	return plan, err
}

func (p *Processor) deliver(
	ctx context.Context,
	recipient models.Recipient,
	text, event string,
) {
	ctx, cancel := context.WithTimeout(ctx, deliveryTimeout)
	defer cancel()

	if err := p.send(ctx, recipient, text); err != nil {
		metrics.AlertsFailed.WithLabelValues(event).Inc()
		p.log.ErrorContext(
			ctx,
			"alert delivery failed",
			"event",
			event,
			"reason",
			metrics.Reason(err),
		)

		return
	}

	metrics.AlertsSent.WithLabelValues(event).Inc()
}

func selectAlerts(
	ctx context.Context,
	q *sqlcgen.Queries,
	report sqlcgen.LockAlertReportRow,
	event string,
	now time.Time,
	skipped bool,
) (alerts, error) {
	rows, err := q.ListMatchingAlertRules(
		ctx,
		sqlcgen.ListMatchingAlertRulesParams{
			Event:    event,
			ReportID: report.ID,
		},
	)
	if err != nil {
		return alerts{}, fmt.Errorf("list matching alert rules: %w", err)
	}

	// Пропуск проверяет приоритет правил перед запасным уведомлением.
	if skipped {
		return alerts{matched: len(rows) != 0}, nil
	}

	plan := alerts{
		title:      report.Title,
		event:      event,
		recipients: make([]models.Recipient, 0, len(rows)),
		matched:    len(rows) != 0,
	}
	for _, row := range rows {
		// Приостановленное правило по-прежнему исключает резервную отправку.
		if !row.Allowed {
			continue
		}

		if event != recovered {
			// UPSERT блокирует запись cooldown и при первом событии.
			n, err := q.ReserveAlertCooldown(
				ctx,
				sqlcgen.ReserveAlertCooldownParams{
					RuleID:          row.ID,
					ReportID:        report.ID,
					Event:           event,
					LastSentAt:      pgtype.Timestamptz{Time: now, Valid: true},
					CooldownMinutes: row.CooldownMinutes,
				},
			)
			if err != nil {
				return alerts{}, fmt.Errorf("reserve alert cooldown: %w", err)
			}

			if n == 0 {
				plan.suppressed++

				continue
			}
		}

		plan.recipients = append(plan.recipients, target(row))
	}

	return plan, nil
}

func target(row sqlcgen.ListMatchingAlertRulesRow) models.Recipient {
	var recipient models.Recipient

	if row.Type != nil {
		recipient.Type = models.RecipientType(*row.Type)
	}

	if row.ChatID != nil && row.ChType != nil {
		recipient.Chat = &models.Chat{ChatID: *row.ChatID, ChType: *row.ChType}
	}

	if row.ThreadID != nil {
		recipient.ThreadID = new(int(*row.ThreadID))
	}

	if row.EmailID != nil {
		recipient.Email = &models.EmailTemplate{Dest: row.Dest, Copy: row.Copy}
	}

	return recipient
}

func formatAlert(run models.Run, title, event string) string {
	text := fmt.Sprintf(
		"Отчёт %s (%s)\nСобытие: %s\nВремя: %s",
		run.ReportName, title, event, run.FinishedAt.UTC().Format(time.RFC3339),
	)
	if event != recovered {
		// Код берётся из фиксированного набора событий, без текста ошибки запуска.
		text += "\nКод ошибки: run_" + event
	}

	return text
}
