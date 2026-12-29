package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DatasetVersion содержит метаданные публикации и безопасный граф при чтении по номеру.
type DatasetVersion struct {
	Version     int           `json:"version"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	PublishedAt time.Time     `json:"published_at"`
	Graph       *DatasetGraph `json:"graph,omitempty"`
}

// Versions возвращает страницу истории от новых публикаций к старым.
func (m *DatasetManager) Versions(
	ctx context.Context,
	id uuid.UUID,
	limit, offset int,
) ([]DatasetVersion, int, error) {
	row, err := m.q.ListDatasetVersions(ctx, sqlcgen.ListDatasetVersionsParams{
		DatasetID:  accessUUID(id),
		Actor:      accessActor(ctx),
		PageSize:   int64(limit),
		PageOffset: int64(offset),
	})

	return datasetPage[DatasetVersion](row.Level, row.Items, row.Total, err)
}

func datasetPage[T any](
	level string,
	raw []byte,
	total int64,
	err error,
) ([]T, int, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, models.ErrNotFound
	}

	if err != nil {
		return nil, 0, err
	}

	if level == datasetUse {
		return nil, 0, auth.ErrPermissionDenied
	}

	var items []T

	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, 0, err
	}

	return items, int(total), nil
}

// Version открывает конкретную публикацию без кода и закрытых настроек.
func (m *DatasetManager) Version(
	ctx context.Context,
	id uuid.UUID,
	version int,
) (DatasetVersion, error) {
	row, err := m.q.ReadDatasetVersion(ctx, sqlcgen.ReadDatasetVersionParams{
		DatasetID: accessUUID(id),
		Actor:     accessActor(ctx),
		Version:   int64(version),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return DatasetVersion{}, models.ErrNotFound
	}

	if err != nil {
		return DatasetVersion{}, err
	}

	if row.Level == datasetUse {
		return DatasetVersion{}, auth.ErrPermissionDenied
	}

	if row.Definition == nil {
		return DatasetVersion{}, models.ErrNotFound
	}

	graph, err := safeDatasetGraph(row.Definition)
	if err != nil {
		return DatasetVersion{}, err
	}

	return DatasetVersion{
		Version:     version,
		Name:        *row.Name,
		Description: *row.Description,
		PublishedAt: row.PublishedAt.Time,
		Graph:       graph,
	}, nil
}

// Publish выпускает черновик или восстанавливает прежнее определение новой публикацией.
func (m *DatasetManager) Publish(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	rollback *int,
) (int, error) {
	action := "dataset.publish"
	if rollback != nil {
		action = "dataset.rollback"
	}

	var (
		version int
		changed bool
	)

	err := m.writeDataset(ctx, id, action, func(q *sqlcgen.Queries) error {
		// Иначе параллельные публикации A → B и B → A могут не увидеть друг друга.
		if err := q.LockDatasetPublications(ctx); err != nil {
			return err
		}

		draft, current, err := lockedDraft(ctx, q, id)
		if err != nil {
			return err
		}

		if current != revision {
			return &models.VersionConflictError{Current: current}
		}

		if rollback != nil {
			if *rollback <= 0 {
				return models.ErrNotFound
			}

			row, readErr := q.ResolveDatasetVersion(
				ctx,
				sqlcgen.ResolveDatasetVersionParams{
					DatasetID: accessUUID(id),
					Version:   int64(*rollback),
				},
			)
			if errors.Is(readErr, pgx.ErrNoRows) {
				return models.ErrNotFound
			}

			if readErr != nil {
				return readErr
			}

			draft = DatasetDraft{
				Name:        row.Name,
				Description: row.Description,
				Definition:  row.Definition,
			}
		}

		version, changed, err = checkPublication(ctx, q, id, draft)
		if err != nil {
			return err
		}

		if err := draft.save(ctx, q, id, revision); err != nil {
			return err
		}

		return q.PublishDataset(
			ctx,
			sqlcgen.PublishDatasetParams{
				ID:      accessUUID(id),
				Version: int64(version),
			},
		)
	})
	if err != nil {
		return 0, err
	}

	if changed {
		m.datasetEvent(ctx, id, "schema_changed")
	}

	return version, nil
}

func checkPublication(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	draft DatasetDraft,
) (int, bool, error) {
	graph, err := draft.validate()
	if err != nil {
		return 0, false, err
	}

	if sourceErr := checkDatasetSources(ctx, q, id, graph); sourceErr != nil {
		return 0, false, sourceErr
	}

	err = store.CheckDatasetConnections(ctx, q, id, graph)
	if errors.Is(err, connection.ErrNotFound) {
		return 0, false, invalidDatasetSource()
	}

	if err != nil {
		return 0, false, err
	}

	resolve := store.DatasetResolver(ctx, q)
	current, err := resolve(id, nil)

	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, err
	}

	var previous *dsl.Dataset

	if current.Latest != 0 {
		previous = new(current.Versions[current.Latest])
	}

	err = dataset.ValidatePublication(
		id,
		graph,
		previous,
		store.AuthorizedDatasetResolver(ctx, q, accessActor(ctx).Bytes),
	)
	switch {
	case errors.Is(err, pgx.ErrNoRows),
		errors.Is(err, models.ErrNotFound),
		errors.Is(err, connection.ErrNotFound):
		return 0, false, invalidDatasetSource()
	case errors.Is(err, dataset.ErrIncompatible):
		return 0, false, &auth.ValidationError{
			Field:   catalogDefinitionField,
			Code:    "incompatible_dataset",
			Message: "Проверьте совместимость таблиц, колонок, параметров и зависимостей.",
		}

	case err != nil:
		return 0, false, err
	}

	changed := previous != nil &&
		!slices.EqualFunc(
			previous.Outputs,
			graph.Outputs,
			func(a, b dsl.DatasetOutput) bool {
				return a.Table == b.Table && slices.Equal(a.Columns, b.Columns)
			},
		)

	return current.Latest + 1, changed, nil
}

// DatasetSource описывает выходы и параметры публикации без графа и значений.
type DatasetSource struct {
	Version    int               `json:"version"`
	Tables     []string          `json:"tables"`
	Parameters []sourceParameter `json:"parameters"`
}

type sourceParameter struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Required   bool   `json:"required"`
	HasDefault bool   `json:"has_default"`
}

// Source возвращает контракт выбранной публикации с уровня использования.
func (m *DatasetManager) Source(
	ctx context.Context,
	id uuid.UUID,
	version int32,
) (DatasetSource, error) {
	var result DatasetSource

	err := m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
		if err := store.CheckDatasetUse(
			ctx,
			q,
			accessActor(ctx),
			id,
		); err != nil {
			return err
		}

		row, err := q.ResolveDatasetVersion(
			ctx,
			sqlcgen.ResolveDatasetVersionParams{
				DatasetID: accessUUID(id),
				Version:   int64(version),
			},
		)
		if err != nil {
			return err
		}

		var definition dsl.Dataset

		if err := json.Unmarshal(row.Definition, &definition); err != nil {
			return err
		}

		result.Version = int(row.Version)
		result.Tables = make([]string, len(definition.Outputs))

		for i, output := range definition.Outputs {
			result.Tables[i] = output.Table
		}

		result.Parameters = make([]sourceParameter, len(definition.Parameters))
		for i, param := range definition.Parameters {
			result.Parameters[i] = sourceParameter{
				Name:       param.Name,
				Type:       string(param.Type),
				Required:   param.Required,
				HasDefault: param.Default != nil,
			}
		}

		return nil
	})

	return result, err
}
