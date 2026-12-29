package exploration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"prism/internal/collector"
	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// TableRequest задаёт чтение таблицы без пользовательского SQL.
type TableRequest struct {
	Kind       connection.Kind `json:"kind"`
	Connection string          `json:"connection"`
	Schema     string          `json:"schema"`
	Table      string          `json:"table"`
}

func (req TableRequest) Valid() bool {
	for _, name := range []string{req.Connection, req.Schema, req.Table} {
		if strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) {
			return false
		}
	}

	return req.Kind == connection.Postgres
}

func (req TableRequest) query(rows int64) string {
	name := pgx.Identifier{req.Schema, req.Table}.Sanitize()

	return fmt.Sprintf("SELECT * FROM %s LIMIT %d", name, rows)
}

// Read проверяет право владельца сессии на конкретный снимок подключения.
func (req TableRequest) Read(
	ctx context.Context,
	owner uuid.UUID,
	queries *sqlcgen.Queries,
	sources connection.Provider,
	rows int64,
) (*table.Table, error) {
	if !req.Valid() || connection.IsLocal(req.Connection) {
		return nil, connection.ErrNotFound
	}

	actor := pgtype.UUID{Bytes: owner, Valid: true}

	allowed, err := queries.CanCompletePostgres(
		ctx,
		sqlcgen.CanCompletePostgresParams{
			Name: req.Connection, Actor: actor,
		},
	)
	if err != nil {
		return nil, err
	}

	if !allowed {
		return nil, connection.ErrNotFound
	}

	entry, err := sources.Get(ctx, req.Kind, req.Connection)
	if err != nil {
		return nil, err
	}

	// Между проверкой имени и чтением снимка подключение могли заменить.
	allowed, err = queries.CanUseReportSource(
		ctx,
		sqlcgen.CanUseReportSourceParams{
			ID:    entry.ID,
			Actor: actor,
		},
	)
	if err != nil {
		return nil, err
	}

	if !allowed {
		return nil, connection.ErrNotFound
	}

	c := postgres.New()
	defer c.Close()

	data, err := c.FetchSource(ctx, collector.SourceRequest{
		Connection: entry,
		Query:      req.query(rows),
	})
	if err != nil {
		return nil, err
	}

	// PostgreSQL допускает даты, которые time.Time не сможет отдать в JSON.
	for i, col := range data.Columns {
		if col.Type != table.Date && col.Type != table.DateTime {
			continue
		}

		for _, row := range data.Rows {
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			if date, ok := row[i].(time.Time); ok &&
				(date.Year() < 0 || date.Year() > 9999) {
				return nil, errors.New("date outside JSON range")
			}
		}
	}

	return data, nil
}
