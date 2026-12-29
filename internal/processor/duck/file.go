package duck

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/export/table"
)

var ErrImportLimit = errors.New("parquet exceeds memory budget")

// ImportParquet читает один серверный файл без доступа к сессии пользовательского SQL.
func ImportParquet(
	ctx context.Context,
	path string,
	memory, rows int64,
) (*table.Table, error) {
	s, err := openSession(ctx, "?threads=1")
	if err != nil {
		return nil, err
	}
	defer s.Close()

	if err := s.Exec(
		ctx,
		"SET allowed_paths = ["+quoteLiteral(path)+"]",
	); err != nil {
		return nil, err
	}

	if err := s.Exec(ctx, "SET enable_external_access = false"); err != nil {
		return nil, err
	}

	if err := s.Exec(ctx, "SET max_temp_directory_size = '0B'"); err != nil {
		return nil, err
	}

	if err := s.Exec(
		ctx,
		"SET memory_limit = ?",
		fmt.Sprintf("%dB", memory),
	); err != nil {
		return nil, err
	}

	query := fmt.Sprintf(
		"SELECT * FROM read_parquet(%s, hive_partitioning=false) LIMIT %d",
		quoteLiteral(path),
		rows,
	)

	// Вне DuckDB каждая ячейка занимает как минимум 16 байт даже для NULL.
	var width, height int64

	dimensions := "SELECT (SELECT count(*) FROM (DESCRIBE " + query + ")), count(*) FROM (" + query + ")"

	if err := s.conn.QueryRowContext(ctx, dimensions).
		Scan(&width, &height); err != nil {
		return nil, err
	}

	if width > 0 && height > memory/16/width {
		return nil, ErrImportLimit
	}

	return s.Materialize(ctx, "uploaded", query)
}
