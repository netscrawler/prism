// Package postgres выполняет SQL в подключениях PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
)

// Fetch выполняет SQL в транзакции только для чтения и возвращает строки с нормализованными типами.
func (c *Collector) Fetch(
	ctx context.Context,
	db, sql string,
	params map[string]string,
) ([]map[string]any, error) {
	t, err := c.acquire(ctx, db)
	if err != nil {
		return nil, err
	}

	defer t.users.Done()

	rows, err := t.fetch(ctx, sql, params)

	return rows, secret.RedactError(err, t.secrets...)
}

func (t *target) fetch(
	ctx context.Context,
	sql string,
	params map[string]string,
) ([]map[string]any, error) {
	// Только чтение и никогда Commit: любая запись откатывается (граница безопасности).
	tx, err := t.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}

	defer func() {
		if rollbackErr := tx.Rollback(
			ctx,
		); rollbackErr != nil &&
			!errors.Is(rollbackErr, pgx.ErrTxClosed) {
			slog.ErrorContext(
				ctx,
				"postgres collector rollback failed",
				slog.Any(
					"error",
					secret.RedactError(rollbackErr, t.secrets...),
				),
			)
		}
	}()

	// SET не принимает bind-параметры, поэтому число подставляем сами.
	if _, err = tx.Exec(
		ctx,
		fmt.Sprintf(
			"SET LOCAL statement_timeout = %d",
			t.timeout.Milliseconds(),
		),
	); err != nil {
		return nil, fmt.Errorf("set statement_timeout: %w", err)
	}

	args := make(pgx.NamedArgs, len(params))
	for k, v := range params {
		args[k] = v
	}

	rows, err := tx.Query(ctx, sql, args)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}

	res, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		return nil, fmt.Errorf("collect rows: %w", err)
	}

	// Нормализация как у Metabase-коллектора: numeric/time/uuid -> float64/строки.
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, fmt.Errorf("marshal rows: %w", err)
	}

	out := []map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("unmarshal rows: %w", err)
	}

	return out, nil
}
