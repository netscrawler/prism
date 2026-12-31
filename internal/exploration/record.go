package exploration

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math"
	"regexp"
	"time"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

var sensitiveParam = regexp.MustCompile(
	`(?i)password|passwd|secret|token|api_?key|authorization|credential|private_?key`,
)

// Snapshot хранит границу результата на момент выполнения.
type Snapshot struct {
	*table.Table

	RowLimit     int64  `json:"row_limit"`
	Completeness string `json:"completeness"`
}

type Result struct {
	Snapshot

	Warning    string `json:"warning,omitempty"`
	Name       string `json:"name"`
	DurationMS *int64 `json:"duration_ms,omitempty"`
}

// Пробная строка нужна только до регистрации результата в DuckDB.
func probeRows(rows int64) int64 {
	if rows == math.MaxInt64 {
		return rows
	}

	return rows + 1
}

func (s *Snapshot) bound(data *table.Table, truncated, uncertain bool) {
	s.Table = data
	s.Completeness = "complete"

	if int64(len(data.Rows)) > s.RowLimit {
		s.Rows = data.Rows[:s.RowLimit:s.RowLimit]
		truncated = true
	}

	switch {
	case truncated:
		s.Completeness = "truncated"

	case uncertain:
		s.Completeness = "unknown"
	}
}

func publicParams[T any](values map[string]T) map[string]T {
	params := maps.Clone(values)
	maps.DeleteFunc(
		params,
		func(name string, _ T) bool { return sensitiveParam.MatchString(name) },
	)

	return params
}

func (h History) checkSources(
	ctx context.Context,
	owner uuid.UUID,
	ids dependencies,
) error {
	q := sqlcgen.New(h.Pool)
	datasets, versions := ids.publications()

	allowed, err := q.CanReadExplorationSources(
		ctx,
		sqlcgen.CanReadExplorationSourcesParams{
			SourceIds:       ids.connections,
			DatasetIds:      datasets,
			DatasetVersions: versions,
			ArtifactIds:     ids.artifacts,
			OwnerID:         pgID(owner),
			Cutoff:          h.cutoff(),
		},
	)
	if err != nil {
		return err
	}

	if !allowed {
		return connection.ErrNotFound
	}

	return dashboardAccess{}.check(ctx, q, ids.dashboards)
}

// CheckExport проверяет права после ожидания текущей операции в личной сессии.
func (m *Sessions) CheckExport(
	ctx context.Context,
	owner, id uuid.UUID,
	history History,
	explorationID *uuid.UUID,
) error {
	return m.use(ctx, owner, id, 0, func(s *session) error {
		if explorationID != nil {
			storage := Storage{Pool: history.Pool}
			if err := storage.CheckExecute(
				ctx,
				owner,
				*explorationID,
			); err != nil {
				return err
			}
		}

		return history.checkSources(ctx, owner, s.sources)
	})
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

	if len(req.DatasetParams) > 0 {
		e.DatasetParams, err = json.Marshal(publicParams(req.DatasetParams))
		if err != nil {
			return nil, err
		}
	}

	var (
		snapshot []byte
		ids      dependencies
		result   Result
	)

	result.RowLimit = limits.Rows

	read := func(ctx context.Context, s *session, rows int64) (*table.Table, dependencies, error) {
		var (
			data                 *table.Table
			readErr              error
			uncertain, truncated bool
		)

		local := req.Kind == "duckdb"
		q := sqlcgen.New(history.Pool)

		switch {
		case req.File != nil:
			data, readErr = readFile(ctx, s.dir, req.Table, req.File, limits)

		case req.ReadTable != nil:
			input, err := req.ReadTable(ctx, probeRows(rows))
			if err != nil {
				return nil, dependencies{}, err
			}

			data, result.Warning = input.Table, input.Warning
			ids, readErr = req.dependencies(input)

		case local:
			ids = s.sources
			uncertain = ids.incomplete

			if err := history.checkSources(ctx, owner, ids); err != nil {
				return nil, dependencies{}, err
			}

			data, truncated, readErr = req.local(ctx, s.db, rows)
			if readErr == nil {
				readErr = dashboardAccess{}.check(ctx, q, ids.dashboards)
			}

		default:
			data, ids.connections, truncated, readErr = req.read(
				ctx,
				owner,
				q,
				sources,
				rows,
			)
			// Приложения могут ограничить ответ у себя, а для таблицы PostgreSQL
			// лимит действует на само чтение без пробной строки.
			uncertain = req.Kind != connection.Postgres ||
				(req.SQL == "" && data != nil && int64(len(data.Rows)) == rows)
		}

		if readErr != nil {
			return nil, dependencies{}, readErr
		}

		result.bound(data, truncated, uncertain)

		if req.File != nil {
			// Parquet допускает NaN и Inf. Проверяем ответ до регистрации таблицы.
			snapshot, readErr = json.Marshal(result.Snapshot)
			if readErr != nil {
				return nil, dependencies{}, ErrInvalidSQL
			}
		}

		source := ids
		if local {
			source = dependencies{}
		}

		source.incomplete = result.Completeness != "complete"

		return data, source, nil
	}
	name, data, execErr := m.execute(ctx, owner, id, limits, read)

	if errors.Is(execErr, ErrNotFound) {
		return nil, execErr
	}

	e.finishedAt = time.Now()
	e.DurationMS = e.finishedAt.Sub(e.StartedAt).Milliseconds()

	if execErr == nil && snapshot == nil {
		snapshot, execErr = json.Marshal(result.Snapshot)
	}

	if execErr == nil {
		e.Rows = int64(len(data.Rows))
		e.Bytes = int64(len(snapshot))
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

	result.Name = name
	if req.SQL != "" {
		result.DurationMS = &e.DurationMS
	}

	return &result, nil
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
	case errors.Is(err, connection.ErrNotFound),
		errors.Is(err, models.ErrNotFound):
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
