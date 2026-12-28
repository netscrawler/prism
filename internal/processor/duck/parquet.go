package duck

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"prism/internal/export/table"
)

// WriteParquet записывает результат в новый файл по пути, заданному сервером.
func WriteParquet(ctx context.Context, path string, data *table.Table) error {
	s, err := openSession(ctx, "?threads=1")
	if err != nil {
		return err
	}
	defer s.Close()

	// INTERVAL в Parquet теряет точность и знак, сохраняем наносекунды.
	types := maps.Clone(inputTypes)

	types[table.Duration] = typeBigInt
	// В TIMESTAMP_NS помещается только часть календарных дат.
	types[table.DateTime] = typeVarchar

	err = s.register(ctx, "dataset", data, types)
	if err != nil {
		return err
	}

	_, err = s.conn.ExecContext(
		ctx,
		"COPY dataset TO "+quoteLiteral(path)+" (FORMAT PARQUET)",
	)

	return err
}

// ReadParquet проверяет схему файла по объявленным колонкам публикации.
func ReadParquet(
	ctx context.Context,
	path string,
	columns []table.Column,
) (*table.Table, error) {
	s, err := openSession(ctx, "?threads=1")
	if err != nil {
		return nil, err
	}
	defer s.Close()

	query := "SELECT * FROM read_parquet(" + quoteLiteral(
		path,
	) + ", hive_partitioning=false)"

	data, err := s.Materialize(ctx, "dataset", query)
	if err != nil {
		return nil, err
	}

	expected := slices.Clone(columns)
	for i, c := range columns {
		if c.Type == table.Duration {
			expected[i].Type = table.Integer
		}

		if c.Type == table.DateTime {
			expected[i].Type = table.String
		}
	}

	if !slices.Equal(data.Columns, expected) {
		return nil, errors.New("duckdb: unexpected parquet schema")
	}

	for i, c := range columns {
		if c.Type != table.Duration && c.Type != table.DateTime {
			continue
		}

		data.Columns[i].Type = c.Type
		for _, row := range data.Rows {
			switch v := row[i].(type) {
			case int64:
				row[i] = time.Duration(v)
			case string:
				row[i], err = time.Parse(time.RFC3339Nano, v)
				if err != nil {
					return nil, err
				}
			}
		}
	}

	return data, nil
}
