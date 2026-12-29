package exploration

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Execute читает таблицу в личную DuckDB и записывает итог независимо от срока жизни сессии.
func (m *Sessions) Execute(
	ctx context.Context,
	owner, id uuid.UUID,
	req TableRequest,
	history History,
	sources connection.Provider,
) (string, *table.Table, error) {
	limits, err := m.limits(ctx, owner)
	if err != nil {
		return "", nil, err
	}

	e := Execution{
		ID:           uuid.New(),
		TableRequest: req,
		StartedAt:    time.Now(),
		RowLimit:     limits.Rows,
	}

	var source pgtype.UUID

	read := func(ctx context.Context, rows int64) (*table.Table, error) {
		data, sourceID, readErr := req.Read(
			ctx,
			owner,
			sqlcgen.New(history.Pool),
			sources,
			rows,
		)

		source = sourceID

		return data, readErr
	}
	name, data, execErr := m.execute(ctx, owner, id, limits, read)

	if errors.Is(execErr, ErrNotFound) {
		return "", nil, execErr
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
		source,
		snapshot,
		limits,
	); err != nil {
		m.log.Error("save exploration history", "execution_id", e.ID)

		return "", nil, err
	}

	return name, data, execErr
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
