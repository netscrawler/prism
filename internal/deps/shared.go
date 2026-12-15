package deps

import (
	"context"
	"fmt"

	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// RecipientsUsingChat возвращает получателей с прямой ссылкой на чат.
func RecipientsUsingChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]sqlcgen.ListRecipientsUsingChatRow, error) {
	rows, err := q.ListRecipientsUsingChat(ctx, &id)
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
	rows, err := q.ListReportsUsingChat(ctx, &id)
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
	rows, err := q.ListReportsUsingRecipient(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list reports using recipient: %w", err)
	}

	return rows, nil
}

// AlertRulesUsingRecipient возвращает ID правил алертов, включая отключённые.
func AlertRulesUsingRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]uuid.UUID, error) {
	rows, err := q.ListAlertRulesUsingRecipient(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list alert rules using recipient: %w", err)
	}

	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = uuid.UUID(row.Bytes)
	}

	return ids, nil
}

// ReportsUsingCron возвращает отчёты, включая архивные, со ссылкой на крон.
func ReportsUsingCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	id int32,
) ([]sqlcgen.ListReportsUsingCronRow, error) {
	rows, err := q.ListReportsUsingCron(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list reports using cron: %w", err)
	}

	return rows, nil
}
