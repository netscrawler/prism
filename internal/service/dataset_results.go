package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// RefreshResult сохраняет выбранный выход в закрытом каталоге сервера.
func (m *DatasetManager) RefreshResult(
	ctx context.Context, dir string, id uuid.UUID, query DatasetQuery,
) error {
	run, err := m.planDataset(ctx, id, query)
	if err != nil {
		return err
	}

	return m.refreshResult(ctx, dir, run, run.recheck)
}

func (m *DatasetManager) refreshResult(
	ctx context.Context,
	dir string,
	run datasetRun,
	check func(context.Context, *sqlcgen.Queries) error,
) error {
	value, err := m.computeDataset(
		ctx,
		run,
		make(map[*dataset.Plan]datasetValue),
	)
	if err != nil {
		return err
	}

	if !value.staleUntil.IsZero() {
		return errors.New("cannot store stale dataset result")
	}

	return m.saveResult(ctx, dir, run, value.data, check)
}

func (m *DatasetManager) saveResult(
	ctx context.Context,
	dir string,
	run datasetRun,
	data *table.Table,
	check func(context.Context, *sqlcgen.Queries) error,
) error {
	if mkdirErr := os.MkdirAll(dir, 0o700); mkdirErr != nil {
		return mkdirErr
	}

	fileID := uuid.New()
	path := filepath.Join(dir, fileID.String()+".parquet")

	record := sqlcgen.InsertDatasetResultParams{
		DatasetID: accessUUID(run.root.ID),
		Version:   int64(run.root.Selection.Version),
		TableName: run.root.Selection.Output.Table,
		PlanKey:   run.key(),
		FileID:    accessUUID(fileID),
	}

	err := duck.WriteParquet(ctx, path, data)
	if err == nil {
		record.Checksum, err = resultChecksum(path)
	}

	inserted := false
	if err == nil {
		err = m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
			// Номер версии выделяется под блокировкой до фиксации транзакции.
			if _, lockErr := q.LockDataset(
				ctx,
				record.DatasetID,
			); lockErr != nil {
				return lockErr
			}

			if checkErr := check(ctx, q); checkErr != nil {
				return checkErr
			}

			insertErr := q.InsertDatasetResult(ctx, record)

			inserted = insertErr == nil

			return insertErr
		})
	}

	// После успешного INSERT исход COMMIT при потере связи неизвестен.
	pgErr, _ := errors.AsType[*pgconn.PgError](err)
	if !inserted || errors.Is(err, pgx.ErrTxCommitRollback) ||
		(pgErr != nil && pgErr.SeverityUnlocalized == "ERROR") {
		removeErr := os.Remove(path)
		if !errors.Is(removeErr, os.ErrNotExist) {
			return errors.Join(err, removeErr)
		}
	}

	return err
}

// StoredResult читает текущую версию без выполнения источников.
func (m *DatasetManager) StoredResult(
	ctx context.Context, dir string, id uuid.UUID, query DatasetQuery,
) (DatasetResult, error) {
	run, err := m.planDataset(ctx, id, query)
	if err != nil {
		return DatasetResult{}, err
	}

	row, err := m.q.CurrentDatasetResult(ctx, run.key())
	if err != nil {
		return DatasetResult{}, queryError(err)
	}

	data, err := readDatasetResult(
		ctx,
		dir,
		row,
		run.root.Selection.Output.Columns,
	)
	if err != nil {
		return DatasetResult{}, err
	}

	return m.deliverDataset(ctx, run, datasetValue{data: data})
}

func readDatasetResult(
	ctx context.Context,
	dir string,
	row sqlcgen.DatasetResult,
	columns []table.Column,
) (*table.Table, error) {
	path := filepath.Join(dir, uuid.UUID(row.FileID.Bytes).String()+".parquet")

	sum, err := resultChecksum(path)
	if err != nil {
		return nil, err
	}

	if !bytes.Equal(sum, row.Checksum) {
		return nil, errors.New("dataset result checksum mismatch")
	}

	return duck.ReadParquet(ctx, path, columns)
}

// cachedDataset объединяет проверку срока, вычисление и публикацию в одном singleflight.
func (m *DatasetManager) cachedDataset(
	ctx context.Context,
	run datasetRun,
	key string,
) (datasetValue, error) {
	if m.resultDir == "" {
		return datasetValue{}, errors.New("dataset cache requires storage.path")
	}

	cache := run.root.Definition.Cache
	row, err := m.q.CurrentDatasetResult(ctx, key)

	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return datasetValue{}, err
	}

	created := row.CreatedAt.Time
	columns := run.root.Selection.Output.Columns

	if row.CreatedAt.Valid &&
		time.Since(created) < time.Duration(cache.TTLSeconds)*time.Second {
		data, readErr := readDatasetResult(ctx, m.resultDir, row, columns)

		return datasetValue{data: data}, readErr
	}

	value, err := m.computeDataset(
		ctx,
		run,
		make(map[*dataset.Plan]datasetValue),
	)
	if err == nil && value.staleUntil.IsZero() {
		// У каждого ожидающего свои права. Согласия источников общие для всего вычисления.
		err = m.saveResult(ctx, m.resultDir, run, value.data, run.checkSources)
	}

	if err == nil {
		return value, nil
	}

	until := created.Add(time.Duration(cache.MaxAgeSeconds) * time.Second)
	if cache.OnError != dsl.DatasetLastSuccess || !row.CreatedAt.Valid ||
		!time.Now().Before(until) {
		return datasetValue{}, err
	}

	// Обновление могло исчерпать весь таймаут. Чтение ограничено и возрастом данных.
	readCtx, cancel := context.WithTimeout(
		context.Background(),
		min(m.timeout, time.Until(until)),
	)
	defer cancel()

	data, readErr := readDatasetResult(readCtx, m.resultDir, row, columns)

	return datasetValue{data: data, staleUntil: until}, readErr
}

func resultChecksum(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return nil, err
	}

	return h.Sum(nil), nil
}
