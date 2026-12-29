package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"time"

	"prism/internal/artifact"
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
	"github.com/jackc/pgx/v5/pgtype"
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

	data, err := m.readCurrent(ctx, dir, run, &row)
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

	return data, &row.ID, nil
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
			record.Checksum, record.SizeBytes, err = resultChecksum(path)
		}
	}

	if err != nil {
		return removeDatasetFile(path, err)
	}

	var expired []pgtype.UUID

	inserted := false

	err = m.resultTx(
		ctx,
		record.DatasetID,
		!external,
		func(q *sqlcgen.Queries) error {
			if checkErr := check(ctx, q); checkErr != nil {
				return checkErr
			}

			if baseErr := verifyDatasetBase(ctx, q, record); baseErr != nil {
				return baseErr
			}

			// До завершения записи удерживаем блокировки согласий и назначения подключения.
			if external {
				sum, writeErr := writeExternal(ctx, cfg, fileID, data)
				if writeErr != nil {
					return writeErr
				}

				record.Checksum = sum
			}

			if insertErr := q.InsertDatasetResult(
				ctx,
				record,
			); insertErr != nil {
				return insertErr
			}

			if retention := run.root.Definition.Retention; retention != nil {
				var pruneErr error

				expired, pruneErr = q.PruneDatasetResults(
					ctx,
					sqlcgen.PruneDatasetResultsParams{
						PlanKey:     record.PlanKey,
						MaxAge:      int64(retention.MaxAgeSeconds),
						MaxVersions: int64(retention.MaxVersions),
					},
				)
				if pruneErr != nil {
					return pruneErr
				}
			}

			// После очистки учитываем только оставшиеся версии. Отказ откатит и удаление.
			if !external {
				limit := m.maxBytes
				if limit == 0 {
					limit = math.MaxInt64
				}

				_, reserveErr := q.ReserveArtifactStorage(
					ctx,
					sqlcgen.ReserveArtifactStorageParams{
						SizeBytes: record.SizeBytes,
						MaxBytes:  limit,
					},
				)
				if errors.Is(reserveErr, pgx.ErrNoRows) {
					return artifact.ErrStorageFull
				}

				if reserveErr != nil {
					return reserveErr
				}
			}

			inserted = true

			return nil
		},
	)

	if err == nil && len(expired) > 0 {
		m.removeExpired(ctx, dir, run, expired)
	}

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

	data, err := m.readCurrent(ctx, dir, run, &row)
	if err != nil {
		return DatasetResult{}, err
	}

	return m.deliverDataset(ctx, run, datasetValue{data: data})
}

// Очистка может удалить объект между выбором метаданных и открытием.
// Повторяем чтение только при смене версии, вместе с её позицией и возрастом.
func (m *DatasetManager) readCurrent(
	ctx context.Context,
	dir string,
	run datasetRun,
	row *sqlcgen.DatasetResult,
) (*table.Table, error) {
	for {
		data, err := run.readDatasetResult(ctx, dir, *row)
		if err == nil || run.root.Definition.Retention == nil ||
			ctx.Err() != nil {
			return data, err
		}

		next, lookupErr := m.q.CurrentDatasetResult(ctx, row.PlanKey)
		if lookupErr != nil || next.ID == row.ID {
			return nil, err
		}

		*row = next
	}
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

	sum, _, err := resultChecksum(path)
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

	ttl := time.Duration(cache.TTLSeconds) * time.Second
	if row.CreatedAt.Valid &&
		time.Since(row.CreatedAt.Time) < ttl {
		id := row.ID
		data, readErr := m.readCurrent(ctx, m.resultDir, run, &row)

		if id == row.ID || time.Since(row.CreatedAt.Time) < ttl {
			return datasetValue{data: data}, readErr
		}
	}

	start := time.Now()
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

	outcome := err
	if outcome == nil && !value.staleUntil.IsZero() {
		outcome = errors.New("stale dataset input")
	}

	m.recordDataset(
		ctx,
		run.root.ID,
		run.root.Selection.Version,
		key,
		start,
		outcome,
	)

	if err == nil {
		return value, nil
	}

	maxAge := time.Duration(cache.MaxAgeSeconds) * time.Second
	until := row.CreatedAt.Time.Add(maxAge)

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

	data, readErr := m.readCurrent(readCtx, m.resultDir, run, &row)

	return datasetValue{
		data:       data,
		staleUntil: row.CreatedAt.Time.Add(maxAge),
	}, readErr
}

func resultChecksum(path string) ([]byte, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()

	h := sha256.New()

	size, err := io.Copy(h, file)
	if err != nil {
		return nil, 0, err
	}

	return h.Sum(nil), size, nil
}
