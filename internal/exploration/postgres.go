package exploration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"prism/internal/collector"
	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// TableRequest задаёт чтение таблицы без пользовательского SQL.
type TableRequest struct {
	DashboardID *uuid.UUID                 `json:"dashboard_id,omitempty"`
	PanelID     string                     `json:"panel_id,omitempty"`
	Filters     map[string]json.RawMessage `json:"filters,omitempty"`
	Repeat      *service.DashboardRepeat   `json:"repeat,omitempty"`
	DatasetID   *uuid.UUID                 `json:"dataset_id,omitempty"`
	Version     *int                       `json:"version,omitempty"`
	RunID       *uuid.UUID                 `json:"run_id,omitempty"`
	ArtifactID  *uuid.UUID                 `json:"artifact_id,omitempty"`
	Kind        connection.Kind            `json:"kind"`
	Connection  string                     `json:"connection"`
	Schema      string                     `json:"schema"`
	Table       string                     `json:"table"`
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

// PostgresSource проверяет доступ пользователя к имени и полученному снимку подключения.
func PostgresSource(
	ctx context.Context, owner uuid.UUID, queries *sqlcgen.Queries,
	sources connection.Provider, name string,
) (connection.Entry, error) {
	if connection.IsLocal(name) {
		return connection.Entry{}, connection.ErrNotFound
	}

	actor := pgtype.UUID{Bytes: owner, Valid: true}

	allowed, err := queries.CanCompletePostgres(
		ctx,
		sqlcgen.CanCompletePostgresParams{
			Name: name, Actor: actor,
		},
	)
	if err != nil {
		return connection.Entry{}, err
	}

	if !allowed {
		return connection.Entry{}, connection.ErrNotFound
	}

	entry, err := sources.Get(ctx, connection.Postgres, name)
	if err != nil {
		return connection.Entry{}, err
	}

	// Между проверкой имени и чтением снимка подключение могли заменить.
	if checkErr := checkSource(ctx, queries, entry.ID, actor); checkErr != nil {
		return connection.Entry{}, checkErr
	}

	return entry, nil
}

func checkSource(
	ctx context.Context,
	queries *sqlcgen.Queries,
	id, actor pgtype.UUID,
) error {
	allowed, err := queries.CanUseReportSource(
		ctx,
		sqlcgen.CanUseReportSourceParams{ID: id, Actor: actor},
	)
	if err != nil {
		return err
	}

	if !allowed {
		return connection.ErrNotFound
	}

	return nil
}

// read проверяет право владельца сессии на конкретный снимок подключения.
func (req SQLRequest) read(
	ctx context.Context,
	owner uuid.UUID,
	queries *sqlcgen.Queries,
	sources connection.Provider,
	rows int64,
) (*table.Table, []pgtype.UUID, bool, error) {
	if req.Kind != connection.Postgres {
		data, ids, err := req.readApplication(ctx, owner, queries, sources)

		return data, ids, false, err
	}

	if req.SQL == "" && !req.Valid() {
		return nil, nil, false, connection.ErrNotFound
	}

	entry, err := PostgresSource(ctx, owner, queries, sources, req.Connection)
	if err != nil {
		return nil, nil, false, err
	}

	var (
		data      *table.Table
		truncated bool
	)

	if req.SQL != "" {
		data, truncated, err = req.postgres(ctx, entry, rows)
	} else {
		c := postgres.New()
		defer c.Close()

		data, err = c.FetchSource(ctx, collector.SourceRequest{
			Connection: entry,
			Query:      req.query(rows),
		})
	}

	if err != nil {
		return nil, nil, false, err
	}

	// PostgreSQL допускает даты, которые time.Time не сможет отдать в JSON.
	for i, col := range data.Columns {
		if col.Type != table.Date && col.Type != table.DateTime {
			continue
		}

		for _, row := range data.Rows {
			if err := ctx.Err(); err != nil {
				return nil, nil, false, err
			}

			if date, ok := row[i].(time.Time); ok &&
				(date.Year() < 0 || date.Year() > 9999) {
				return nil, nil, false, errors.New("date outside JSON range")
			}
		}
	}

	return data, []pgtype.UUID{entry.ID}, truncated, nil
}
