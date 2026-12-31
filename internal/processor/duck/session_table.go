package duck

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

const (
	typeUBigInt     = "UBIGINT"
	typeUHugeInt    = "UHUGEINT"
	typeHugeInt     = "HUGEINT"
	typeInteger     = "INTEGER"
	typeDate        = "DATE"
	typeTimestampNS = "TIMESTAMP_NS"
	typeTimestampTZ = "TIMESTAMP WITH TIME ZONE"
	typeVarchar     = "VARCHAR"
	typeBigInt      = "BIGINT"
	typeFloat       = "FLOAT"
	typeDouble      = "DOUBLE"
	typeBoolean     = "BOOLEAN"
)

// first сохраняет тип поля даже на пустом входе.
func (s *Session) physicalType(
	ctx context.Context,
	relation, field string,
) (string, error) {
	var typ string

	err := s.conn.QueryRowContext(ctx, "SELECT typeof(first("+field+")) FROM "+relation+" WHERE false").
		Scan(&typ)

	return typ, err
}

// DistinctOptions возвращает упорядоченные значения уже вычисленной колонки.
func (s *Session) DistinctOptions(
	ctx context.Context,
	name, field string,
) (*table.Table, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck // Ошибка из DESCRIBE или Commit возвращается вызывающему.

	relation := quoteIdentifier(name)

	columns, selections, err := describe(ctx, tx, relation, decimalDouble)
	if err != nil {
		return nil, err
	}

	index := slices.IndexFunc(columns, func(column table.Column) bool {
		return column.Name == field
	})
	if index < 0 {
		return nil, errors.New("duckdb: unknown options column")
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	column := quoteIdentifier(field)
	query := "SELECT DISTINCT " + selections[index] + " AS " + column + " FROM " + relation +
		" WHERE " + column + " IS NOT NULL ORDER BY 1 LIMIT 1000"

	return s.Materialize(ctx, "__report_parameter_options", query)
}

type decimalMode int

const (
	decimalDouble decimalMode = iota
	decimalString
	decimalExact
)

func readTable(
	ctx context.Context,
	tx *sql.Tx,
	quotedName string,
	mode decimalMode,
) (*table.Table, error) {
	columns, selections, err := describe(ctx, tx, quotedName, mode)
	if err != nil {
		return nil, err
	}

	//nolint:gosec // The name and column identifiers are already escaped.
	rows, err := tx.QueryContext(
		ctx,
		"SELECT "+strings.Join(selections, ", ")+" FROM "+quotedName,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := &table.Table{Columns: columns, Rows: make([][]any, 0)}
	targets := make([]any, len(columns))

	for rows.Next() {
		row := make([]any, len(columns))
		for i := range row {
			targets[i] = &row[i]
		}

		if err := rows.Scan(targets...); err != nil {
			return nil, err
		}

		for i, value := range row {
			if interval, ok := value.(duckdb.Interval); ok {
				duration, err := intervalDuration(interval)
				if err != nil {
					return nil, fmt.Errorf(
						"duckdb: column %q: %w",
						columns[i].Name,
						err,
					)
				}

				row[i] = duration
			}
		}

		result.Rows = append(result.Rows, row)
	}

	return result, rows.Err()
}

func describe(
	ctx context.Context,
	tx *sql.Tx,
	quotedName string,
	mode decimalMode,
) ([]table.Column, []string, error) {
	rows, err := tx.QueryContext(ctx, "DESCRIBE "+quotedName)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var (
		columns    []table.Column
		selections []string
	)

	for rows.Next() {
		var (
			name, sqlType string
			discard       any
		)

		if err := rows.Scan(
			&name,
			&sqlType,
			&discard,
			&discard,
			&discard,
			&discard,
		); err != nil {
			return nil, nil, err
		}

		kind, projection, err := outputType(sqlType, quoteIdentifier(name))
		if err != nil {
			return nil, nil, fmt.Errorf("duckdb: column %q: %w", name, err)
		}

		column := table.Column{Name: name, Type: kind}
		if mode != decimalDouble && strings.HasPrefix(sqlType, "DECIMAL(") {
			projection = quoteIdentifier(name) + "::VARCHAR"

			if mode == decimalString {
				column.Type = table.String
			} else if _, err := fmt.Sscanf(sqlType, "DECIMAL(%d,%d)", &column.DecimalWidth, &column.DecimalScale); err != nil {
				return nil, nil, err
			}
		}

		columns = append(columns, column)
		selections = append(selections, projection)
	}

	return columns, selections, rows.Err()
}

// Приведения используются только при чтении Go-представления, сохраняя исходные типы для следующего SQL.
func outputType(sqlType, column string) (table.Type, string, error) {
	switch {
	case strings.HasSuffix(sqlType, "]"),
		strings.HasPrefix(sqlType, "STRUCT("),
		strings.HasPrefix(sqlType, "MAP("),
		sqlType == "JSON":
		return table.String, "to_json(" + column + ")::VARCHAR", nil
	case strings.HasPrefix(sqlType, "DECIMAL("),
		sqlType == typeHugeInt, sqlType == typeUHugeInt, sqlType == typeFloat, sqlType == typeDouble:
		return table.Number, column + "::DOUBLE", nil
	}

	switch sqlType {
	case "TINYINT",
		"SMALLINT",
		typeInteger,
		typeBigInt,
		"UTINYINT",
		"USMALLINT",
		"UINTEGER",
		typeUBigInt:
		return table.Integer, column + "::BIGINT", nil
	case typeBoolean:
		return table.Boolean, column, nil
	case typeVarchar:
		return table.String, column, nil
	case typeDate:
		return table.Date, column, nil
	case "TIMESTAMP",
		"TIMESTAMP_S",
		"TIMESTAMP_MS",
		typeTimestampNS,
		typeTimestampTZ:
		return table.DateTime, column, nil
	case "INTERVAL":
		return table.Duration, column, nil
	default:
		return "", "", fmt.Errorf("unsupported DuckDB type %s", sqlType)
	}
}

func intervalDuration(interval duckdb.Interval) (time.Duration, error) {
	// DuckDB при приведении интервала к фиксированной длительности считает месяц за 30 дней.
	days := int64(interval.Months)*30 + int64(interval.Days)
	nanos := new(big.Int).Mul(big.NewInt(days), big.NewInt(int64(24*time.Hour)))
	nanos.Add(
		nanos,
		new(
			big.Int,
		).Mul(big.NewInt(interval.Micros), big.NewInt(int64(time.Microsecond))),
	)

	if !nanos.IsInt64() {
		return 0, errors.New("INTERVAL exceeds the duration range")
	}

	return time.Duration(nanos.Int64()), nil
}
