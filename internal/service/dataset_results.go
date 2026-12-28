package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"

	"prism/internal/db/sqlcgen"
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
	run, err := m.beginDataset(ctx, id, query)
	if err != nil {
		return err
	}

	result, err := m.waitDataset(ctx, run)
	if err != nil {
		return err
	}

	if mkdirErr := os.MkdirAll(dir, 0o700); mkdirErr != nil {
		return mkdirErr
	}

	fileID := uuid.New()
	path := filepath.Join(dir, fileID.String()+".parquet")
	data := &table.Table{Columns: result.Columns, Rows: result.Rows}

	record := sqlcgen.InsertDatasetResultParams{
		DatasetID: accessUUID(id),
		Version:   int64(result.Version),
		TableName: result.Table,
		PlanKey:   run.key(),
		FileID:    accessUUID(fileID),
	}

	if err = duck.WriteParquet(ctx, path, data); err == nil {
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

			if checkErr := run.recheck(ctx, q); checkErr != nil {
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

	output := run.root.Selection.Output
	path := filepath.Join(dir, uuid.UUID(row.FileID.Bytes).String()+".parquet")

	sum, err := resultChecksum(path)
	if err != nil {
		return DatasetResult{}, err
	}

	if !bytes.Equal(sum, row.Checksum) {
		return DatasetResult{}, errors.New("dataset result checksum mismatch")
	}

	data, err := duck.ReadParquet(ctx, path, output.Columns)
	if err != nil {
		return DatasetResult{}, err
	}

	err = m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
		return run.recheck(ctx, q)
	})
	if err != nil {
		return DatasetResult{}, err
	}

	return DatasetResult{
		Version: run.root.Selection.Version,
		Table:   output.Table,
		Columns: data.Columns,
		Rows:    data.Rows,
	}, nil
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
