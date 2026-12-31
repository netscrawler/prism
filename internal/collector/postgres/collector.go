// Package postgres выполняет SQL в подключениях PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// FetchSource выполняет SQL с настройками принятого снимка подключения.
func (c *Collector) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	args := make(pgx.NamedArgs, len(req.Params))
	for k, v := range req.Params {
		args[k] = v
	}

	return c.fetch(ctx, req.Connection, req.Query, []any{args}, nil)
}

type sqlRead struct {
	limit     int64
	truncated bool
}

// ReadSQL выполняет запрос исследования и сообщает, была ли строка за границей выдачи.
func ReadSQL(
	ctx context.Context,
	entry connection.Entry,
	query string,
	args []any,
	limit int64,
) (*table.Table, bool, error) {
	c := New()
	defer c.Close()

	read := sqlRead{limit: limit}
	data, err := c.fetch(ctx, entry, query, args, &read)

	return data, read.truncated, err
}

func (c *Collector) fetch(
	ctx context.Context,
	entry connection.Entry,
	query string,
	args []any,
	read *sqlRead,
) (*table.Table, error) {
	t, release, err := c.acquireSnapshot(ctx, entry)
	if err != nil {
		return nil, err
	}
	defer release()

	result, err := t.query(ctx, query, args, read)
	pgErr, ok := errors.AsType[*pgconn.PgError](err)

	if ok && pgErr.Code == "42601" {
		return nil, collector.ErrPostgresSyntax
	}

	return result, secret.RedactError(err, t.secrets...)
}

// Имена результатов в DuckDB должны различаться без учёта регистра ASCII.
func distinctFields(
	fields []pgconn.FieldDescription,
) []pgconn.FieldDescription {
	fields = slices.Clone(fields)

	counts := make(map[string]int, len(fields))

	for i, field := range fields {
		base := table.IdentifierKey(field.Name)
		key := base

		for counts[key] > 0 {
			counts[base]++

			fields[i].Name = field.Name + "_" + strconv.Itoa(counts[base])
			key = table.IdentifierKey(fields[i].Name)
		}

		counts[key] = 1
	}

	return fields
}

func sourceTable(rows pgx.Rows, read *sqlRead) (*table.Table, error) {
	fields := rows.FieldDescriptions()
	if read != nil {
		fields = distinctFields(fields)
	}

	order := make([]string, len(fields))

	for i, field := range fields {
		order[i] = field.Name
	}

	defer rows.Close()

	var values []map[string]any

	for rows.Next() {
		if read != nil && int64(len(values)) == read.limit {
			read.truncated = true

			break
		}

		cells, err := rows.Values()
		if err != nil {
			return nil, err
		}

		record := make(map[string]any, len(cells))
		for i, cell := range cells {
			record[order[i]] = cell
		}

		values = append(values, record)
	}

	rows.Close()

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if decodeErr := decodeNumerics(fields, values); decodeErr != nil {
		return nil, decodeErr
	}

	result, err := table.FromMaps(values, order)
	if err != nil {
		return nil, err
	}

	for i, field := range fields {
		if kind, ok := postgresTypes[field.DataTypeOID]; ok {
			result.Columns[i].Type = kind
		}
	}

	return result, nil
}

// Типы PostgreSQL сохраняются, даже если результат пуст или содержит только NULL.
var postgresTypes = map[uint32]table.Type{
	pgtype.BoolOID:        table.Boolean,
	pgtype.Int2OID:        table.Integer,
	pgtype.Int4OID:        table.Integer,
	pgtype.Int8OID:        table.Integer,
	pgtype.Float4OID:      table.Number,
	pgtype.Float8OID:      table.Number,
	pgtype.NumericOID:     table.Number,
	pgtype.DateOID:        table.Date,
	pgtype.TimestampOID:   table.DateTime,
	pgtype.TimestamptzOID: table.DateTime,
}

func decodeNumerics(
	fields []pgconn.FieldDescription,
	values []map[string]any,
) error {
	for _, field := range fields {
		if field.DataTypeOID != pgtype.NumericOID {
			continue
		}

		for _, row := range values {
			n, ok := row[field.Name].(pgtype.Numeric)
			if !ok {
				continue
			}

			f, err := n.Float64Value()
			if err != nil {
				return fmt.Errorf("column %q: %w", field.Name, err)
			}

			row[field.Name] = nil
			if f.Valid {
				row[field.Name] = f.Float64
			}
		}
	}

	return nil
}

func (t *target) query(
	ctx context.Context,
	sql string,
	args []any, read *sqlRead,
) (*table.Table, error) {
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

	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("query: %w", err)
	}

	result, err := sourceTable(rows, read)
	if err != nil {
		return nil, fmt.Errorf("collect rows: %w", err)
	}

	return result, nil
}
