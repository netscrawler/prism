package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"time"

	"prism/internal/connection"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/params"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// RefreshResult сохраняет выбранный выход в хранилище публикации.
func (m *DatasetManager) RefreshResult(
	ctx context.Context, dir string, id uuid.UUID, query DatasetQuery,
) error {
	run, err := m.planDataset(ctx, id, query)
	if err != nil {
		return err
	}

	_, err = m.refreshResult(ctx, dir, run, run.recheck)

	return err
}

func (m *DatasetManager) refreshResult(
	ctx context.Context,
	dir string,
	run datasetRun,
	check func(context.Context, *sqlcgen.Queries) error,
) (*int64, error) {
	var (
		record   sqlcgen.InsertDatasetResultParams
		previous *table.Table
		load     dsl.IncrementalLoad
	)

	out := run.root.Selection.Output
	if policy := run.root.Definition.Materialization; policy != nil {
		load = policy.Incremental[out.Table]
	}

	if load.Mode != "" {
		var err error

		previous, record.BaseID, err = m.incrementalBase(ctx, dir, run)
		if err != nil {
			return record.BaseID, err
		}
	}

	value, err := m.computeDataset(
		ctx,
		run,
		make(map[*dataset.Plan]datasetValue),
	)
	if err != nil {
		return record.BaseID, err
	}

	if !value.staleUntil.IsZero() {
		return record.BaseID, errors.New("cannot store stale dataset result")
	}

	if load.Mode != "" {
		position := run.graphs[run.root].Params.Values[dsl.DatasetLastValue]

		value.data, position, err = mergeDataset(
			load,
			previous,
			value.data,
			position,
		)
		if err != nil {
			return record.BaseID, err
		}

		if position != nil {
			record.LastValue, err = json.Marshal(position)
			if err != nil {
				return record.BaseID, err
			}
		}
	}

	return record.BaseID, m.saveResult(ctx, dir, run, value.data, record, check)
}

func (m *DatasetManager) incrementalBase(
	ctx context.Context,
	dir string,
	run datasetRun,
) (*table.Table, *int64, error) {
	row, err := m.q.CurrentDatasetResult(ctx, run.key())
	if errors.Is(err, pgx.ErrNoRows) {
		// Нулевая база защищает от двух одновременных первых загрузок.
		return nil, &row.ID, nil
	}

	if err != nil {
		return nil, &row.ID, err
	}

	if row.LastValue != nil {
		if positionErr := run.setDatasetPosition(
			row.LastValue,
		); positionErr != nil {
			return nil, &row.ID, positionErr
		}
	}

	data, err := run.readDatasetResult(ctx, dir, row)

	return data, &row.ID, err
}

func (r datasetRun) setDatasetPosition(raw []byte) error {
	snap := r.graphs[r.root]
	decls := snap.DSL.Parameters

	var position any

	if decls[len(decls)-1].Type == params.TypeInteger {
		var id int64

		if err := json.Unmarshal(raw, &id); err != nil {
			return err
		}

		position = id
	} else {
		var date time.Time

		if err := json.Unmarshal(raw, &date); err != nil {
			return err
		}

		position = date
	}

	snap.Params.Values = maps.Clone(snap.Params.Values)
	snap.Params.Values[dsl.DatasetLastValue] = position
	r.graphs[r.root] = snap

	return nil
}

func (m *DatasetManager) saveResult(
	ctx context.Context,
	dir string,
	run datasetRun,
	data *table.Table,
	record sqlcgen.InsertDatasetResultParams,
	check func(context.Context, *sqlcgen.Queries) error,
) error {
	fileID := uuid.New()
	path := filepath.Join(dir, fileID.String()+".parquet")

	record.DatasetID = accessUUID(run.root.ID)
	record.Version = int64(run.root.Selection.Version)
	record.TableName = run.root.Selection.Output.Table
	record.PlanKey = run.key()
	record.FileID = accessUUID(fileID)

	cfg, external := run.storage[run.root].Config.(connection.PostgresConfig)
	if !external && run.root.Definition.StorageConnection != "" {
		return connection.ErrNotFound
	}

	var err error

	if !external {
		if mkdirErr := os.MkdirAll(dir, 0o700); mkdirErr != nil {
			return mkdirErr
		}

		err = duck.WriteParquet(ctx, path, data)
		if err == nil {
			record.Checksum, err = resultChecksum(path)
		}
	}

	if err != nil {
		return removeDatasetFile(path, err)
	}

	inserted := false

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

		// До завершения записи удерживаем блокировки согласий и назначения подключения.
		if external {
			sum, writeErr := writeExternal(ctx, cfg, fileID, data)
			if writeErr != nil {
				return writeErr
			}

			record.Checksum = sum
		}

		insertErr := q.InsertDatasetResult(ctx, record)

		inserted = insertErr == nil

		return insertErr
	})

	// После успешного INSERT исход COMMIT при потере связи неизвестен.
	pgErr, _ := errors.AsType[*pgconn.PgError](err)
	if inserted && !errors.Is(err, pgx.ErrTxCommitRollback) &&
		(pgErr == nil || pgErr.SeverityUnlocalized != "ERROR") {
		return err
	}

	if !external {
		return removeDatasetFile(path, err)
	}

	if record.Checksum == nil {
		return err
	}

	cleanup, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		m.timeout,
	)

	defer cancel()

	return errors.Join(err, dropExternal(cleanup, cfg, fileID))
}

func removeDatasetFile(path string, cause error) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return cause
	}

	return errors.Join(cause, err)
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

	data, err := run.readDatasetResult(ctx, dir, row)
	if err != nil {
		return DatasetResult{}, err
	}

	return m.deliverDataset(ctx, run, datasetValue{data: data})
}

func (r datasetRun) readDatasetResult(
	ctx context.Context,
	dir string,
	row sqlcgen.DatasetResult,
) (*table.Table, error) {
	columns := r.root.Selection.Output.Columns
	id := uuid.UUID(row.FileID.Bytes)

	if r.root.Definition.StorageConnection != "" {
		cfg, ok := r.storage[r.root].Config.(connection.PostgresConfig)
		if !ok {
			return nil, connection.ErrNotFound
		}

		return readExternal(ctx, cfg, id, columns, row.Checksum)
	}

	path := filepath.Join(dir, id.String()+".parquet")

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
	if m.resultDir == "" && run.root.Definition.StorageConnection == "" {
		return datasetValue{}, errors.New("dataset cache requires storage.path")
	}

	cache := run.root.Definition.Cache
	row, err := m.q.CurrentDatasetResult(ctx, key)

	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return datasetValue{}, err
	}

	created := row.CreatedAt.Time
	if row.CreatedAt.Valid &&
		time.Since(created) < time.Duration(cache.TTLSeconds)*time.Second {
		data, readErr := run.readDatasetResult(ctx, m.resultDir, row)

		return datasetValue{data: data}, readErr
	}

	value, err := m.computeDataset(
		ctx,
		run,
		make(map[*dataset.Plan]datasetValue),
	)
	if err == nil && value.staleUntil.IsZero() {
		// У каждого ожидающего свои права. Согласия источников общие для всего вычисления.
		err = m.saveResult(
			ctx,
			m.resultDir,
			run,
			value.data,
			sqlcgen.InsertDatasetResultParams{},
			run.checkSources,
		)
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

	data, readErr := run.readDatasetResult(readCtx, m.resultDir, row)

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
