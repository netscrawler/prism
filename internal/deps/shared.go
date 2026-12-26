package deps

import (
	"context"
	"fmt"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// RecipientsUsingChat возвращает получателей с прямой ссылкой на чат.
func RecipientsUsingChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]sqlcgen.ListRecipientsUsingChatRow, error) {
	rows, err := q.ListRecipientsUsingChat(
		ctx,
		sqlcgen.ListRecipientsUsingChatParams{Actor: actor(ctx), ChatID: &id},
	)
	if err != nil {
		return nil, fmt.Errorf("list recipients using chat: %w", err)
	}

	return rows, nil
}

// ReportsUsingChat возвращает отчёты, включая архивные, через их получателей.
func ReportsUsingChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]sqlcgen.ListReportsUsingChatRow, error) {
	rows, err := q.ListReportsUsingChat(
		ctx,
		sqlcgen.ListReportsUsingChatParams{Actor: actor(ctx), ChatID: &id},
	)
	if err != nil {
		return nil, fmt.Errorf("list reports using chat: %w", err)
	}

	return rows, nil
}

// ReportsUsingRecipient возвращает отчёты, включая архивные, со ссылкой на получателя.
func ReportsUsingRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]sqlcgen.ListReportsUsingRecipientRow, error) {
	rows, err := q.ListReportsUsingRecipient(
		ctx,
		sqlcgen.ListReportsUsingRecipientParams{
			Actor:       actor(ctx),
			RecipientID: id,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list reports using recipient: %w", err)
	}

	return rows, nil
}

// AlertRulesUsingRecipient возвращает видимые ID правил и признак скрытых ссылок.
func AlertRulesUsingRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]uuid.UUID, bool, error) {
	rows, err := q.ListAlertRulesUsingRecipient(
		ctx,
		sqlcgen.ListAlertRulesUsingRecipientParams{
			Actor:       actor(ctx),
			RecipientID: id,
		},
	)
	if err != nil {
		return nil, false, fmt.Errorf(
			"list alert rules using recipient: %w",
			err,
		)
	}

	var ids []uuid.UUID

	for _, row := range rows {
		if row.Visible {
			ids = append(ids, uuid.UUID(row.ID.Bytes))
		}
	}

	return ids, len(rows) > len(ids), nil
}

// ReportsUsingCron возвращает отчёты, включая архивные, со ссылкой на крон.
func ReportsUsingCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]sqlcgen.ListReportsUsingCronRow, error) {
	rows, err := q.ListReportsUsingCron(
		ctx,
		sqlcgen.ListReportsUsingCronParams{Actor: actor(ctx), CronID: id},
	)
	if err != nil {
		return nil, fmt.Errorf("list reports using cron: %w", err)
	}

	return rows, nil
}

func actor(ctx context.Context) pgtype.UUID {
	p, ok := auth.PrincipalFrom(ctx)

	return pgtype.UUID{Bytes: p.AccountID, Valid: ok}
}
