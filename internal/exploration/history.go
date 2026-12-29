package exploration

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// History хранит личный журнал независимо от времени жизни сессий DuckDB.
type History struct {
	Pool *pgxpool.Pool
}

// Execution описывает завершённое чтение без строк и реквизитов подключения.
type Execution struct {
	TableRequest

	finishedAt    time.Time
	ExplorationID *uuid.UUID      `json:"exploration_id,omitempty"`
	SQL           string          `json:"sql,omitempty"`
	Params        json.RawMessage `json:"params,omitempty"`

	ID         uuid.UUID `json:"id"`
	StartedAt  time.Time `json:"started_at"`
	DurationMS int64     `json:"duration_ms"`
	RowLimit   int64     `json:"row_limit"`
	Rows       int64     `json:"rows"`
	Bytes      int64     `json:"bytes"`
	Status     string    `json:"status"`
	ErrorCode  string    `json:"error_code"`
	Available  bool      `json:"available"`
}

// Save записывает итоги и освобождает место за счёт старейших снимков.
func (h History) Save(
	ctx context.Context, owner uuid.UUID, e Execution,
	sources []pgtype.UUID, data []byte, limits auth.EffectiveLimits,
) error {
	params := sqlcgen.RecordExplorationParams{
		ID:             pgtype.UUID{Bytes: e.ID, Valid: true},
		OwnerID:        pgtype.UUID{Bytes: owner, Valid: true},
		StartedAt:      pgtype.Timestamptz{Time: e.StartedAt, Valid: true},
		FinishedAt:     pgtype.Timestamptz{Time: e.finishedAt, Valid: true},
		DurationMs:     e.DurationMS,
		Kind:           string(e.Kind),
		ConnectionName: e.Connection,
		SchemaName:     e.Schema,
		TableName:      e.Table,
		RowLimit:       e.RowLimit,
		Status:         e.Status,
		ErrorCode:      e.ErrorCode,
		RowCount:       e.Rows,
		Bytes:          e.Bytes,
		SqlText:        e.SQL,
		Params:         e.Params,
	}
	if e.ExplorationID != nil {
		params.ExplorationID = pgID(*e.ExplorationID)
	}

	if e.Status != "success" {
		return sqlcgen.New(h.Pool).RecordExploration(ctx, params)
	}

	return db.ExecTx(ctx, h.Pool, func(q *sqlcgen.Queries) error {
		// Новая команда после блокировки видит снимки параллельных сессий.
		if err := q.LockExplorationOwner(ctx, params.OwnerID); err != nil {
			return err
		}

		if err := q.RecordExploration(ctx, params); err != nil {
			return err
		}

		expires := e.finishedAt.Add(
			time.Duration(limits.RetentionSeconds) * time.Second,
		)
		if e.Bytes <= limits.TempBytes && time.Now().Before(expires) {
			err := q.SaveExplorationResult(
				ctx,
				sqlcgen.SaveExplorationResultParams{
					ExecutionID: params.ID, SourceIds: sources, Data: data,
					ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
				},
			)
			if err != nil {
				return err
			}
		}

		return q.TrimExplorationResults(
			ctx,
			sqlcgen.TrimExplorationResultsParams{
				OwnerID: params.OwnerID, Budget: limits.TempBytes,
			},
		)
	})
}

// Search возвращает последние 100 совпадений по SQL, подключению, схеме или таблице.
func (h History) Search(
	ctx context.Context,
	owner uuid.UUID,
	q string,
) ([]Execution, error) {
	rows, err := sqlcgen.New(h.Pool).
		SearchExplorationHistory(ctx, sqlcgen.SearchExplorationHistoryParams{
			OwnerID: pgtype.UUID{Bytes: owner, Valid: true}, Q: q,
		})
	if err != nil {
		return nil, err
	}

	entries := make([]Execution, len(rows))
	for i, r := range rows {
		entries[i] = Execution{
			Kind: connection.Kind(r.Kind), Connection: r.ConnectionName,
			Schema: r.SchemaName, Table: r.TableName,
			ID:         r.ID.Bytes,
			SQL:        r.SqlText,
			Params:     r.Params,
			StartedAt:  r.StartedAt.Time,
			DurationMS: r.DurationMs,
			RowLimit:   r.RowLimit,
			Rows:       r.RowCount,
			Bytes:      r.Bytes,
			Status:     r.Status,
			ErrorCode:  r.ErrorCode,
			Available:  r.Available,
		}
		if r.ExplorationID.Valid {
			entries[i].ExplorationID = new(uuid.UUID(r.ExplorationID.Bytes))
		}
	}

	return entries, nil
}

// Result выдаёт исходный JSON только при действующем доступе к источнику.
func (h History) Result(
	ctx context.Context,
	owner, id uuid.UUID,
) ([]byte, error) {
	return sqlcgen.New(h.Pool).
		GetExplorationResult(ctx, sqlcgen.GetExplorationResultParams{
			OwnerID:     pgtype.UUID{Bytes: owner, Valid: true},
			ExecutionID: pgtype.UUID{Bytes: id, Valid: true},
		})
}

// Run удаляет просроченные снимки, даже если новых выполнений нет.
func (h History) Run(ctx context.Context, log *slog.Logger) {
	queries := sqlcgen.New(h.Pool)
	ticker := time.NewTicker(time.Minute)

	defer ticker.Stop()

	for {
		if err := queries.ExpireExplorationResults(
			ctx,
		); err != nil &&
			ctx.Err() == nil {
			log.Error("expire exploration results", "error", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
