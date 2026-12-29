package service

import (
	"context"
	"errors"
	"path/filepath"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrDatasetInUse не раскрывает закрытых потребителей.
var ErrDatasetInUse = errors.New("dataset in use")

// DatasetConsumer указывает на доступный пользователю объект кабинета.
type DatasetConsumer struct {
	Kind string    `json:"kind"`
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Href string    `json:"href"`
}

// Consumers возвращает прямых потребителей с учётом текущих прав.
func (m *DatasetManager) Consumers(
	ctx context.Context,
	id uuid.UUID,
	limit, offset int,
) ([]DatasetConsumer, int, error) {
	row, err := m.q.ListDatasetConsumers(
		ctx,
		sqlcgen.ListDatasetConsumersParams{
			DatasetID: accessUUID(
				id,
			),
			Actor:      accessActor(ctx),
			PageSize:   int64(limit),
			PageOffset: int64(offset),
		},
	)

	return datasetPage[DatasetConsumer](row.Level, row.Items, row.Total, err)
}

func lifecycleRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	remove bool,
) (int64, error) {
	row, err := q.DatasetLifecycleAccess(
		ctx,
		sqlcgen.DatasetLifecycleAccessParams{
			ID:    accessUUID(id),
			Actor: accessActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, models.ErrNotFound
	}

	if err != nil {
		return 0, err
	}

	if row.Archived && !remove {
		return 0, models.ErrNotFound
	}

	if row.Level != datasetManage {
		return 0, auth.ErrPermissionDenied
	}

	return row.Revision, nil
}

func lifecycleAction(remove bool) string {
	if remove {
		return "dataset.delete"
	}

	return "dataset.archive"
}

// CheckLifecycle проверяет доступ до возврата ошибки If-Match.
func (m *DatasetManager) CheckLifecycle(
	ctx context.Context,
	id uuid.UUID,
	remove bool,
) error {
	_, err := lifecycleRevision(ctx, m.q, id, remove)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return m.AuditDenied(ctx, lifecycleAction(remove))
	}

	return err
}

// Retire архивирует свободный набор или окончательно удаляет его вместе с публикациями.
func (m *DatasetManager) Retire(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	remove bool,
) error {
	var files []pgtype.UUID

	err := m.writeDataset(
		ctx,
		id,
		lifecycleAction(remove),
		func(q *sqlcgen.Queries) error {
			if err := q.LockDatasetPublications(ctx); err != nil {
				return err
			}

			key := accessUUID(id)
			if _, err := q.LockDataset(ctx, key); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return models.ErrNotFound
				}

				return err
			}

			current, err := lifecycleRevision(ctx, q, id, remove)
			if err != nil {
				return err
			}

			if current != revision {
				return &models.VersionConflictError{Current: current}
			}

			used, err := q.DatasetInUse(ctx, key)
			if err != nil {
				return err
			}

			if used {
				return ErrDatasetInUse
			}

			if !remove {
				return q.ArchiveDataset(ctx, key)
			}

			files, err = q.LocalDatasetFiles(ctx, key)
			if err != nil {
				return err
			}

			if len(files) > 0 && m.resultDir == "" {
				return errors.New("dataset deletion requires storage.path")
			}

			return q.DeleteDataset(ctx, key)
		},
	)
	if err != nil {
		return err
	}

	for _, file := range files {
		path := filepath.Join(
			m.resultDir,
			uuid.UUID(file.Bytes).String()+".parquet",
		)
		if err := removeDatasetFile(path, nil); err != nil {
			m.log.ErrorContext(
				ctx,
				"dataset result cleanup failed",
				"dataset",
				id,
				"error",
				err,
			)
		}
	}

	return nil
}
