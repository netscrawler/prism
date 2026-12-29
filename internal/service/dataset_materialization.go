package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/store"

	"github.com/google/uuid"
)

// Refresh обновляет выходы текущей материализованной публикации.
func (m *DatasetManager) Refresh(ctx context.Context, id uuid.UUID) error {
	return m.refresh(ctx, id, 0)
}

func checkRefreshAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) error {
	row, err := q.DatasetLifecycleAccess(
		ctx,
		sqlcgen.DatasetLifecycleAccessParams{
			ID:    accessUUID(id),
			Actor: accessActor(ctx),
		},
	)
	if err != nil {
		return queryError(err)
	}

	if row.Archived {
		return models.ErrNotFound
	}

	if row.Level != "edit" && row.Level != datasetManage {
		return auth.ErrPermissionDenied
	}

	return nil
}

func refreshDefinition(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	version *int,
) (dsl.Dataset, int, error) {
	if err := checkRefreshAccess(ctx, q, id); err != nil {
		return dsl.Dataset{}, 0, err
	}

	actor := accessActor(ctx).Bytes
	resolve := store.AuthorizedDatasetResolver(ctx, q, actor)

	pub, err := resolve(id, version)
	if version == nil {
		version = &pub.Latest
	}

	d := pub.Versions[*version]
	if err != nil {
		return d, *version, queryError(err)
	}

	return d, *version, store.CheckDatasetInputs(ctx, q, actor, d)
}

func (m *DatasetManager) refresh(
	ctx context.Context,
	id uuid.UUID,
	expected int,
) (outcome error) {
	start := time.Now()

	d, version, err := refreshDefinition(ctx, m.q, id, nil)
	if err != nil {
		// У захваченного тика уже есть версия, даже если доступ к источнику отозван.
		if expected != 0 {
			m.recordDataset(ctx, id, expected, "", start, err)
		} else if d.Materialization != nil {
			m.recordDataset(ctx, id, version, "", start, err)
		}

		return err
	}

	if expected != 0 && expected != version {
		return models.ErrNotFound
	}

	if d.Materialization == nil {
		return &auth.ValidationError{
			Field:   "definition/materialization",
			Code:    "not_materialized",
			Message: "В публикации не настроена материализация.",
		}
	}

	defer func() { m.recordDataset(ctx, id, version, "", start, outcome) }()

	if m.resultDir == "" && d.StorageConnection == "" {
		return errors.New("dataset materialization requires storage.path")
	}

	var limit *int64

	if d.Materialization.Dataset != nil {
		// Пока читается справочник, другой процесс может успешно завершить обновление.
		last, limitErr := m.q.DatasetResultLimit(
			ctx,
			sqlcgen.DatasetResultLimitParams{
				DatasetID: accessUUID(id),
				Version:   int64(version),
			},
		)
		if limitErr != nil {
			return limitErr
		}

		limit = &last
	}

	rows, sourceKey, err := m.combinations(ctx, d.Materialization)
	if err == nil {
		rows, err = uniqueCombinations(d.Parameters, rows)
	}

	if err != nil {
		return m.failRefresh(ctx, id, version, "", limit, err)
	}

	var failure error

	for _, row := range rows {
		for _, out := range d.Outputs {
			if err := ctx.Err(); err != nil {
				return err
			}

			query := DatasetQuery{
				Table:   out.Table,
				Version: &version,
				Params:  row,
			}

			refreshErr := m.refreshOutput(ctx, id, query, sourceKey)
			if refreshErr != nil {
				failure = errors.Join(failure, refreshErr)
			}
		}
	}

	return failure
}

func uniqueCombinations(
	decls []params.Decl,
	rows []map[string]json.RawMessage,
) ([]map[string]json.RawMessage, error) {
	seen := make(map[string]bool, len(rows))

	unique := rows[:0]

	for _, row := range rows {
		values, issues := params.Validate(decls, row)
		if len(issues) > 0 {
			return nil, invalidDatasetSource()
		}

		key, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}

		if seen[string(key)] {
			continue
		}

		seen[string(key)] = true

		unique = append(unique, row)
	}

	return unique, nil
}

func (m *DatasetManager) combinations(
	ctx context.Context,
	c *dsl.DatasetMaterialization,
) ([]map[string]json.RawMessage, string, error) {
	src := c.Dataset
	if src == nil {
		return c.StaticCombinations(), "", nil
	}

	run, err := m.beginDataset(
		ctx,
		src.ID,
		DatasetQuery{Table: src.Table, Version: src.Version},
	)
	if err != nil {
		return nil, "", err
	}

	result, err := m.waitDataset(ctx, run)
	if err != nil {
		return nil, "", err
	}

	if result.Warning != "" {
		return nil, "", invalidDatasetSource()
	}

	indexes := make(map[string]int, len(result.Columns))
	for i, col := range result.Columns {
		indexes[col.Name] = i
	}

	rows := make([]map[string]json.RawMessage, len(result.Rows))
	for i, row := range result.Rows {
		values := make(map[string]json.RawMessage, len(src.Columns))
		for name, col := range src.Columns {
			j, ok := indexes[col]
			if !ok || j >= len(row) {
				return nil, "", invalidDatasetSource()
			}

			value := row[j]
			if date, ok := value.(time.Time); ok &&
				result.Columns[j].Type == table.Date {
				value = date.Format(time.DateOnly)
			}

			raw, err := json.Marshal(value)
			if err != nil {
				return nil, "", err
			}

			values[name] = raw
		}

		rows[i] = values
	}

	return rows, run.root.Key, nil
}

func (m *DatasetManager) refreshOutput(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
	sourceKey string,
) error {
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()

	run, err := m.planDataset(ctx, id, query)
	if err != nil {
		return err
	}

	// За время чтения комбинаций могла смениться публикация справочника.
	if src := run.root.Inputs[""]; src != nil && src.Key != sourceKey {
		return invalidDatasetSource()
	}

	check := func(ctx context.Context, q *sqlcgen.Queries) error {
		if checkErr := checkRefreshAccess(ctx, q, id); checkErr != nil {
			return checkErr
		}

		return run.recheck(ctx, q)
	}

	baseID, err := m.refreshResult(ctx, m.resultDir, run, check)
	if err == nil {
		return nil
	}

	return m.failRefresh(
		ctx,
		id,
		run.root.Selection.Version,
		run.key(),
		baseID,
		err,
	)
}

// Пустой ключ означает общий сбой до разделения на комбинации.
func (m *DatasetManager) failRefresh(
	ctx context.Context,
	id uuid.UUID,
	version int,
	key string,
	baseID *int64,
	cause error,
) error {
	// Таймаут вычисления не должен отменять фиксацию сбоя.
	record, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.timeout)
	defer cancel()

	err := m.datasetTx(record, func(q *sqlcgen.Queries) error {
		if _, _, err := refreshDefinition(record, q, id, &version); err != nil {
			return err
		}

		return q.FailDatasetRefresh(
			record,
			sqlcgen.FailDatasetRefreshParams{
				DatasetID: accessUUID(id),
				Version:   int64(version),
				PlanKey:   key,
				BaseID:    baseID,
			},
		)
	})

	return errors.Join(cause, err)
}

func (m *DatasetManager) materialized(
	ctx context.Context,
	run datasetRun,
) (datasetValue, error) {
	row, err := m.q.CurrentDatasetResult(ctx, run.key())
	if err != nil {
		return datasetValue{}, queryError(err)
	}

	id := row.ID
	policy := run.root.Definition.Materialization

	until, err := materializedDeadline(policy, row)
	if err != nil {
		return datasetValue{}, err
	}

	data, err := m.readCurrent(ctx, m.resultDir, run, &row)
	if err != nil {
		return datasetValue{}, err
	}

	if id != row.ID {
		until, err = materializedDeadline(policy, row)
	}

	return datasetValue{data: data, staleUntil: until}, err
}

func materializedDeadline(
	policy *dsl.DatasetMaterialization,
	row sqlcgen.DatasetResult,
) (time.Time, error) {
	if !row.RefreshFailed {
		return time.Time{}, nil
	}

	until := row.CreatedAt.Time.Add(
		time.Duration(policy.MaxAgeSeconds) * time.Second,
	)
	if policy.OnError != dsl.DatasetLastSuccess || !time.Now().Before(until) {
		return time.Time{}, models.ErrNotFound
	}

	return until, nil
}
