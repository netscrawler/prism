package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"support_bot/internal/connection"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CreateDSL сохраняет проверенное определение и привязки одной транзакцией.
func (s *ReportStore) CreateDSL(
	ctx context.Context,
	raw []byte,
	recipients []models.Recipient,
	crons []models.Cron,
	provider connection.Provider,
) error {
	return s.createDSL(ctx, s.pool, raw, recipients, crons, provider)
}

func (s *ReportStore) createDSL(
	ctx context.Context,
	pool txBeginner,
	raw []byte,
	recipients []models.Recipient,
	crons []models.Cron,
	provider connection.Provider,
) error {
	result := dsl.Validate(raw, dsl.ValidationContext{})
	if !result.Valid {
		return result.Fields[0]
	}

	report, err := dsl.Parse(raw)
	if err != nil {
		return err
	}

	if !slices.Equal(
		report.Recipients,
		entityNames(
			recipients,
			func(r models.Recipient) string { return r.Name },
		),
	) ||
		!slices.Equal(
			report.Crons,
			entityNames(crons, func(c models.Cron) string { return c.Name }),
		) {
		return errors.New("shared entities do not match report DSL")
	}

	source, fromSource := provider.(*connection.Source)
	database := fromSource && source.Mode() == connection.DBMode

	if !database {
		for _, node := range report.Nodes {
			if err := checkNodeConnection(ctx, node, provider); err != nil {
				return err
			}
		}
	}

	return ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		if database {
			for _, node := range report.Nodes {
				if err := lockNodeConnection(ctx, q, node); err != nil {
					return fmt.Errorf("node %q connection: %w", node.ID, err)
				}
			}
		}

		if err := checkNodeReferences(ctx, q, report.Nodes); err != nil {
			return err
		}

		id, err := q.CreateReportDSL(ctx, sqlcgen.CreateReportDSLParams{
			ID:   pgtype.UUID{Bytes: uuid.New(), Valid: true},
			Name: report.Name, Dsl: raw, Active: report.Active,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrAlreadyExist
		}

		if err != nil {
			return fmt.Errorf("create report: %w", err)
		}

		if linkErr := s.linkRecipients(ctx, q, id, recipients); linkErr != nil {
			return linkErr
		}

		if len(crons) == 0 {
			return nil
		}

		if linkErr := s.linkCrons(ctx, q, id, crons); linkErr != nil {
			return linkErr
		}

		_, err = db.BumpSchedulerRevision(ctx, q)

		return err
	})
}

func entityNames[T any](items []T, name func(T) string) []string {
	names := make([]string, len(items))
	for i, item := range items {
		names[i] = name(item)
	}

	return names
}

func checkNodeReferences(
	ctx context.Context,
	q *sqlcgen.Queries,
	nodes []dsl.Node,
) error {
	var secrets []string

	for _, node := range nodes {
		if node.Component != "src.http" && node.Component != "xf.lua" {
			continue
		}

		var props struct {
			Secret     string `json:"secret"`
			ScriptName string `json:"script_name"`
		}

		if err := json.Unmarshal(node.Properties, &props); err != nil {
			return fmt.Errorf("read node references: %w", err)
		}

		if props.Secret != "" {
			secrets = append(secrets, props.Secret)
		}

		if props.ScriptName != "" {
			if _, err := q.GetScriptByName(ctx, props.ScriptName); err != nil {
				return fmt.Errorf(
					"script %q: %w",
					props.ScriptName,
					translateNoRows(err),
				)
			}
		}
	}

	slices.Sort(secrets)

	for _, name := range slices.Compact(secrets) {
		if _, err := q.LockSecretReference(ctx, name); err != nil {
			return fmt.Errorf("secret %q: %w", name, translateNoRows(err))
		}
	}

	return nil
}

// linkCrons создаёт или переиспользует кроны отчёта и привязывает их к нему.
func (s *ReportStore) linkCrons(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID pgtype.UUID,
	crons []models.Cron,
) error {
	for _, cron := range crons {
		cID, err := s.getOrCreateCron(ctx, q, cron)
		if err != nil {
			return fmt.Errorf("process cron %q: %w", cron.Name, err)
		}

		if err := q.LinkCronToReport(
			ctx,
			sqlcgen.LinkCronToReportParams{ReportID: reportID, CronID: cID},
		); err != nil {
			return fmt.Errorf("link cron %d: %w", cID, err)
		}
	}

	return nil
}

// linkRecipients создаёт или переиспользует получателей отчёта и привязывает
// их к нему.
func (s *ReportStore) linkRecipients(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID pgtype.UUID,
	recipients []models.Recipient,
) error {
	for _, recipient := range recipients {
		rID, err := s.getOrCreateRecipient(ctx, q, recipient)
		if err != nil {
			return fmt.Errorf(
				"process recipient %q: %w",
				recipient.Name,
				err,
			)
		}

		if err := q.LinkRecipientToReport(
			ctx,
			sqlcgen.LinkRecipientToReportParams{
				ReportID:    reportID,
				RecipientID: rID,
			},
		); err != nil {
			return fmt.Errorf("link recipient %d: %w", rID, err)
		}
	}

	return nil
}

// getOrCreateCron возвращает существующее расписание или создаёт его.
func (s *ReportStore) getOrCreateCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	cron models.Cron,
) (int32, error) {
	id, err := q.FindCronIDByName(ctx, cron.Name)
	if err == nil {
		return id, nil
	}

	if !errors.Is(translateNoRows(err), models.ErrNotFound) {
		return 0, fmt.Errorf("find cron: %w", err)
	}

	if _, cronErr := models.NewCron(cron.Cron); cronErr != nil {
		return 0, cronErr
	}

	eventType, err := checkedInt32(cron.EventType)
	if err != nil {
		return 0, fmt.Errorf("cron event type: %w", err)
	}

	return q.CreateCron(ctx, sqlcgen.CreateCronParams{
		PublicID: pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Cron:     cron.Cron, Name: cron.Name, Description: &cron.Description,
		IsActive: cron.IsActive, EventType: eventType,
	})
}

// getOrCreateRecipient возвращает существующего получателя или создаёт его.
func (s *ReportStore) getOrCreateRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipient models.Recipient,
) (int32, error) {
	id, err := q.FindRecipientIDByName(ctx, recipient.Name)
	if err == nil {
		return id, nil
	}

	if !errors.Is(translateNoRows(err), models.ErrNotFound) {
		return 0, fmt.Errorf("find recipient: %w", err)
	}

	return s.createRecipient(ctx, q, recipient)
}

// createRecipient создаёт получателя отчёта и его настройки доставки.
func (s *ReportStore) createRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipient models.Recipient,
) (int32, error) {
	var chatID, emailID *int32

	if recipient.Chat != nil {
		id, err := s.getOrCreateChat(ctx, q, *recipient.Chat)
		if err != nil {
			return 0, err
		}

		chatID = &id
	}

	if recipient.Email != nil {
		id, err := q.CreateEmailTemplate(ctx, sqlcgen.CreateEmailTemplateParams{
			Dest: recipient.Email.Dest, Copy: recipient.Email.Copy,
			Subject: recipient.Email.Subject, Body: recipient.Email.Body,
		})
		if err != nil {
			return 0, err
		}

		emailID = &id
	}

	var threadID *int32

	if recipient.ThreadID != nil {
		v, err := checkedInt32(*recipient.ThreadID)
		if err != nil {
			return 0, fmt.Errorf("recipient thread ID: %w", err)
		}

		threadID = &v
	}

	recipientType := string(recipient.Type)

	return q.CreateRecipient(ctx, sqlcgen.CreateRecipientParams{
		PublicID:                pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Name:                    recipient.Name,
		Config:                  recipient.Config,
		RemotePath:              recipient.RemotePath,
		ChatID:                  chatID,
		ThreadID:                threadID,
		EmailID:                 emailID,
		Type:                    &recipientType,
		NeedDeleteAfterEndOfDay: &recipient.NeedDeleteAfterEndOfDay,
	})
}

// getOrCreateChat возвращает существующий чат или создаёт его.
func (s *ReportStore) getOrCreateChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	chat models.Chat,
) (int32, error) {
	chat.ChType = cmp.Or(chat.ChType, models.ChatTypeTg)

	id, err := q.FindChatIDByChannel(ctx, sqlcgen.FindChatIDByChannelParams{
		ChatID: chat.ChatID, ChType: chat.ChType,
	})
	if err == nil {
		return id, nil
	}

	if !errors.Is(translateNoRows(err), models.ErrNotFound) {
		return 0, err
	}

	return q.CreateChat(ctx, sqlcgen.CreateChatParams{
		PublicID:    pgtype.UUID{Bytes: uuid.New(), Valid: true},
		ChatID:      chat.ChatID,
		Title:       chat.Title,
		Type:        chat.Type,
		Description: chat.Description,
		IsActive:    chat.IsActive,
		ChType:      chat.ChType,
	})
}
