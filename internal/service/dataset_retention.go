package service

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// DatasetResultVersion описывает сохранённые данные без реквизитов хранилища.
type DatasetResultVersion struct {
	ID        int64     `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Current   bool      `json:"current"`
}

func (r datasetRun) retained(
	ctx context.Context,
	q *sqlcgen.Queries,
	id *int64,
) ([]sqlcgen.DatasetResult, error) {
	if err := r.recheck(ctx, q); err != nil {
		return nil, err
	}

	args := sqlcgen.RetainedDatasetResultsParams{PlanKey: r.key(), ResultID: id}
	if retention := r.root.Definition.Retention; retention != nil {
		args.MaxAge = int64(retention.MaxAgeSeconds)
	}

	return q.RetainedDatasetResults(ctx, args)
}

// ResultHistory перечисляет доступные версии от текущей к самой ранней.
func (m *DatasetManager) ResultHistory(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
) ([]DatasetResultVersion, error) {
	run, err := m.planDataset(ctx, id, query)
	if err != nil {
		return nil, err
	}

	var items []DatasetResultVersion

	txErr := m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
		access, err := q.DatasetLifecycleAccess(
			ctx,
			sqlcgen.DatasetLifecycleAccessParams{
				ID:    accessUUID(id),
				Actor: accessActor(ctx),
			},
		)
		if err != nil {
			return err
		}

		if access.Level == datasetUse {
			return auth.ErrPermissionDenied
		}

		rows, err := run.retained(ctx, q, nil)
		if err != nil {
			return err
		}

		items = make([]DatasetResultVersion, len(rows))
		for i, row := range rows {
			items[i] = DatasetResultVersion{
				ID:        row.ID,
				CreatedAt: row.CreatedAt.Time,
				Current:   i == 0,
			}
		}

		return nil
	})

	return items, txErr
}

// RestoreResult публикует независимую копию с исходными временем данных и позицией загрузки.
func (m *DatasetManager) RestoreResult(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
	resultID int64,
) error {
	if err := checkRefreshAccess(ctx, m.q, id); err != nil {
		return err
	}

	run, planErr := m.planDataset(ctx, id, query)
	if planErr != nil {
		return planErr
	}

	var row sqlcgen.DatasetResult

	check := func(ctx context.Context, q *sqlcgen.Queries) error {
		if err := checkRefreshAccess(ctx, q, id); err != nil {
			return err
		}

		rows, err := run.retained(ctx, q, &resultID)
		if err != nil {
			return err
		}

		if len(rows) == 0 {
			return models.ErrNotFound
		}

		row = rows[0]

		return nil
	}

	if err := m.datasetTx(
		ctx,
		func(q *sqlcgen.Queries) error { return check(ctx, q) },
	); err != nil {
		return err
	}

	if m.resultDir == "" && run.root.Definition.StorageConnection == "" {
		return errors.New("dataset restore requires storage.path")
	}

	data, err := run.readDatasetResult(ctx, m.resultDir, row)
	if err != nil {
		if checkErr := check(ctx, m.q); checkErr != nil {
			return queryError(checkErr)
		}

		return err
	}

	record := sqlcgen.InsertDatasetResultParams{
		LastValue: row.LastValue,
		CreatedAt: row.CreatedAt,
	}

	err = m.saveResult(ctx, m.resultDir, run, data, record, check)
	if errors.Is(err, artifact.ErrStorageFull) {
		m.datasetEvent(ctx, id, "quota")
	}

	return err
}

// Повторяем только захват блокировки со старым снимком, до записи данных.
func (m *DatasetManager) resultTx(
	ctx context.Context,
	id pgtype.UUID,
	local bool,
	write func(*sqlcgen.Queries) error,
) error {
	for {
		retry := false
		err := m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
			_, lockErr := q.LockDatasetResults(ctx, id)
			if lockErr == nil && local {
				_, lockErr = q.LockArtifactStorage(ctx)
			}

			if lockErr != nil {
				pgErr, ok := errors.AsType[*pgconn.PgError](lockErr)

				retry = ok && pgErr.Code == "40001"

				return lockErr
			}

			return write(q)
		})

		if !retry {
			return err
		}
	}
}

func verifyDatasetBase(
	ctx context.Context,
	q *sqlcgen.Queries,
	record sqlcgen.InsertDatasetResultParams,
) error {
	if record.BaseID == nil {
		return nil
	}

	current, err := q.CurrentDatasetResult(ctx, record.PlanKey)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	if current.ID != *record.BaseID {
		return errors.New("dataset result changed during refresh")
	}

	return nil
}

func (m *DatasetManager) removeExpired(
	ctx context.Context,
	dir string,
	run datasetRun,
	files []pgtype.UUID,
) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.timeout)
	defer cancel()

	cfg, external := run.storage[run.root].Config.(connection.PostgresConfig)
	remove := func() error {
		var failure error

		for _, file := range files {
			id := uuid.UUID(file.Bytes)

			var err error

			if external {
				err = dropExternal(ctx, cfg, id)
			} else {
				err = removeDatasetFile(
					filepath.Join(dir, id.String()+".parquet"),
					nil,
				)
			}

			failure = errors.Join(failure, err)
		}

		return failure
	}

	var err error

	if external {
		err = m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
			if sourceErr := run.checkSources(ctx, q); sourceErr != nil {
				return sourceErr
			}

			return remove()
		})
	} else {
		err = remove()
	}

	if err != nil {
		m.log.ErrorContext(
			ctx,
			"dataset result cleanup failed",
			"dataset",
			run.root.ID,
			"error",
			err,
		)
	}
}
