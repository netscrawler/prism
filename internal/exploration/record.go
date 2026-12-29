package exploration

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"time"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var sensitiveParam = regexp.MustCompile(
	`(?i)password|passwd|secret|token|api_?key|authorization|credential|private_?key`,
)

type Result struct {
	*table.Table

	Name       string `json:"name"`
	DurationMS *int64 `json:"duration_ms,omitempty"`
}

func publicParams(values map[string]string) map[string]string {
	params := maps.Clone(values)
	maps.DeleteFunc(
		params,
		func(name, _ string) bool { return sensitiveParam.MatchString(name) },
	)

	return params
}

// Execute загружает результат в личную DuckDB и записывает итог независимо от срока жизни сессии.
func (m *Sessions) Execute(
	ctx context.Context,
	owner, id uuid.UUID,
	req SQLRequest,
	history History,
	sources connection.Provider,
) (*Result, error) {
	limits, err := m.limits(ctx, owner)
	if err != nil {
		return nil, err
	}

	e := Execution{
		ID:            uuid.New(),
		TableRequest:  req.TableRequest,
		ExplorationID: req.ExplorationID,
		SQL:           req.SQL,
		StartedAt:     time.Now(),
		RowLimit:      limits.Rows,
	}

	if len(req.Params) > 0 {
		e.Params, err = json.Marshal(publicParams(req.Params))
		if err != nil {
			return nil, err
		}
	}

	var ids []pgtype.UUID

	read := func(ctx context.Context, s *session, rows int64) (*table.Table, pgtype.UUID, error) {
		q := sqlcgen.New(history.Pool)
		if req.Kind == "duckdb" {
			ids = append([]pgtype.UUID{}, s.sources...)

			allowed, checkErr := q.CanReadExplorationSources(
				ctx,
				sqlcgen.CanReadExplorationSourcesParams{
					SourceIds: ids,
					OwnerID:   pgtype.UUID{Bytes: owner, Valid: true},
				},
			)
			if checkErr != nil {
				return nil, pgtype.UUID{}, checkErr
			}

			if !allowed {
				return nil, pgtype.UUID{}, connection.ErrNotFound
			}

			data, localErr := req.local(ctx, s.db, rows)

			return data, pgtype.UUID{}, localErr
		}

		data, source, readErr := req.read(
			ctx,
			owner,
			q,
			sources,
			rows,
		)

		ids = []pgtype.UUID{source}

		return data, source, readErr
	}
	name, data, execErr := m.execute(ctx, owner, id, limits, read)

	if errors.Is(execErr, ErrNotFound) {
		return nil, execErr
	}

	e.finishedAt = time.Now()
	e.DurationMS = e.finishedAt.Sub(e.StartedAt).Milliseconds()

	var snapshot []byte

	if execErr == nil {
		snapshot, execErr = json.Marshal(data)
		if execErr == nil {
			e.Rows = int64(len(data.Rows))
			e.Bytes = int64(len(snapshot))
		}
	}

	e.Status, e.ErrorCode = executionStatus(execErr)

	// Отмена HTTP-запроса не должна прервать запись его итога.
	saveCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		10*time.Second,
	)
	defer cancel()

	if err := history.Save(
		saveCtx,
		owner,
		e,
		ids,
		snapshot,
		limits,
	); err != nil {
		m.log.Error("save exploration history", "execution_id", e.ID)

		return nil, err
	}

	if execErr != nil {
		return nil, execErr
	}

	result := &Result{Table: data, Name: name}
	if req.SQL != "" {
		result.DurationMS = &e.DurationMS
	}

	return result, nil
}

func executionStatus(err error) (string, string) {
	const failed = "failed"

	switch {
	case err == nil:
		return "success", ""
	case errors.Is(err, context.Canceled):
		return "canceled", "canceled"
	case errors.Is(err, context.DeadlineExceeded), statementTimeout(err):
		return "timeout", "timeout"
	case errors.Is(err, connection.ErrNotFound):
		return failed, "not_found"
	case errors.Is(err, ErrLimit):
		return failed, "limit"
	default:
		return failed, "execution_failed"
	}
}

// SQLSTATE 57014 также возвращается при ручной отмене запроса.
func statementTimeout(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)

	return ok && pgErr.Code == "57014" &&
		(pgErr.Message == "canceling statement due to statement timeout" ||
			pgErr.Message == "выполнение оператора отменено из-за тайм-аута")
}
