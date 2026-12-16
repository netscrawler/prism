package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/runlog"
	"support_bot/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	cleanupInterval    = time.Hour
	cleanupRetryFor    = 7 * 24 * time.Hour
	cleanupTimeout     = 5 * time.Minute
	cleanupStateFailed = "failed"
)

type msgDeleter interface {
	DeleteMsg(context.Context, models.SentMessage) error
}

// Deleter обрабатывает обязательства удаления под блокировкой исполнителя.
type Deleter struct {
	pool     *pgxpool.Pool
	events   <-chan models.Event
	tg       msgDeleter
	max      msgDeleter
	alerter  runlog.Alerter
	log      *slog.Logger
	location *time.Location
	now      func() time.Time
}

// NewDeleter связывает реестр очистки с каналами доставки.
func NewDeleter(
	pool *pgxpool.Pool, events <-chan models.Event, tg, maxAdapter msgDeleter,
	alerter runlog.Alerter, location *time.Location, log *slog.Logger,
) *Deleter {
	return &Deleter{
		pool: pool, events: events, tg: tg, max: maxAdapter, alerter: alerter,
		location: location, now: time.Now, log: log.With("module", "deleter"),
	}
}

// Run обрабатывает просроченные обязательства при старте, по расписанию и по тикам.
func (d *Deleter) Run(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()

	events := d.events
	for {
		select {
		case <-ctx.Done():
			return
		case event, open := <-events:
			if !open {
				events = nil

				continue
			}

			if event.Type != models.EventTypeDeleteSentReport {
				continue
			}

		case <-timer.C:
		}

		d.runDue(ctx)

		now := d.now().In(d.location)
		timer.Reset(min(cleanupInterval, models.NextDayStart(now).Sub(now)))
	}
}

func (d *Deleter) runDue(ctx context.Context) {
	for ctx.Err() == nil {
		err := d.attempt(ctx)
		if err == nil {
			continue
		}

		if !errors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
			d.log.WarnContext(
				ctx,
				"cleanup pass failed",
				"reason",
				metrics.Reason(err),
			)
		}

		return
	}
}

func (d *Deleter) attempt(ctx context.Context) error {
	started := d.now()
	runID := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	var obligation sqlcgen.DeleteObligation

	err := db.ExecTx(ctx, d.pool, func(q *sqlcgen.Queries) error {
		if err := runqueue.CheckLease(ctx, q); err != nil {
			return err
		}

		var err error

		obligation, err = q.ClaimDeleteObligation(
			ctx,
			sqlcgen.ClaimDeleteObligationParams{
				AttemptedAt: pgtype.Timestamptz{Time: started, Valid: true},
				RetryBefore: pgtype.Timestamptz{
					Time:  started.Add(-cleanupInterval),
					Valid: true,
				},
			},
		)
		if err != nil {
			return err
		}

		return q.StartCleanupRun(ctx, sqlcgen.StartCleanupRunParams{
			RunID:        runID,
			ObligationID: obligation.ID,
			StartedAt:    pgtype.Timestamptz{Time: started, Valid: true},
			DeadlineAt: pgtype.Timestamptz{
				Time:  started.Add(cleanupTimeout),
				Valid: true,
			},
		})
	})
	if err != nil {
		return err
	}

	querier := sqlcgen.New(d.pool)
	deleteErr := runqueue.CheckLease(ctx, querier)

	if deleteErr == nil && obligation.FirstFailedAt.Valid &&
		started.After(obligation.FirstFailedAt.Time.Add(cleanupRetryFor)) {
		deleteErr = errors.New("cleanup retry window expired")
	}

	if deleteErr == nil {
		attempt, cancel := context.WithTimeout(ctx, cleanupTimeout)

		deleteErr = d.deleteMessage(attempt, obligation)

		cancel()
	}

	return d.finish(ctx, runID, obligation, deleteErr)
}

func (d *Deleter) deleteMessage(
	ctx context.Context,
	obligation sqlcgen.DeleteObligation,
) error {
	msg := models.SentMessage{
		ChatID:   obligation.ChatID,
		ThreadID: int(obligation.ThreadID),
	}
	if obligation.Channel == models.ChatTypeMax {
		msg.MessageIDStr = &obligation.MessageID

		return d.max.DeleteMsg(ctx, msg)
	}

	id, err := strconv.Atoi(obligation.MessageID)
	if err != nil {
		return fmt.Errorf("parse Telegram message id: %w", err)
	}

	msg.MessageID = id

	return d.tg.DeleteMsg(ctx, msg)
}

func (d *Deleter) finish(
	ctx context.Context, runID pgtype.UUID,
	obligation sqlcgen.DeleteObligation, deleteErr error,
) error {
	finished := d.now()
	result := sqlcgen.FinishRunningRunParams{
		ID:         runID,
		FinishedAt: pgtype.Timestamptz{Time: finished, Valid: true},
		State:      "succeeded",
	}
	update := sqlcgen.FinishDeleteObligationParams{
		ID:    obligation.ID,
		State: "done",
	}

	switch {
	case deleteErr != nil && (ctx.Err() != nil || errors.Is(deleteErr, runqueue.ErrExecutorUnavailable)):
		result.State, result.ErrorCode = "interrupted", "process_interrupted"
		update.State = "pending"

	case deleteErr != nil:
		result.State, result.ErrorCode = cleanupStateFailed, "cleanup_failed"
		result.ErrorMessage = "Сообщение не удалось удалить."
		update.State = "pending"
		update.FirstFailure = result.FinishedAt

		if obligation.FirstFailedAt.Valid &&
			!finished.Before(
				obligation.FirstFailedAt.Time.Add(cleanupRetryFor),
			) {
			update.State = cleanupStateFailed
		}
	}

	writeCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		5*time.Second,
	)
	defer cancel()

	err := db.ExecTx(writeCtx, d.pool, func(q *sqlcgen.Queries) error {
		count, err := q.FinishRunningRun(writeCtx, result)
		if err != nil {
			return err
		}

		if count != 1 {
			return errors.New("cleanup run is no longer running")
		}

		return q.FinishDeleteObligation(writeCtx, update)
	})
	if err != nil {
		return err
	}

	if update.State == cleanupStateFailed {
		text := fmt.Sprintf(
			"⚠️ Окончательная ошибка очистки сообщения. Запуск %s.",
			uuid.UUID(runID.Bytes),
		)
		alertCtx, stop := context.WithTimeout(
			context.WithoutCancel(ctx),
			cleanupTimeout,
		)

		defer stop()

		if err := d.alerter.Alert(alertCtx, text); err != nil {
			d.log.WarnContext(
				alertCtx,
				"cleanup notification failed",
				"reason",
				metrics.Reason(err),
			)
		}
	}

	return nil
}
