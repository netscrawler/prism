// Package duck выполняет SQL-обработку данных в DuckDB.
package duck

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"support_bot/internal/models"

	// Register the DuckDB database/sql driver.
	_ "github.com/duckdb/duckdb-go/v2"
)

// DB хранит соединение с DuckDB и выведенные схемы таблиц.
type DB struct {
	// db содержит соединение с DuckDB.
	db *sql.DB

	// schema хранит типы столбцов по имени таблицы.
	schema map[string]map[string]string
}

// New открывает базу DuckDB в памяти и подготавливает учёт схем.
func New() (*DB, error) {
	db, err := sql.Open("duckdb", "")
	if err != nil {
		return nil, fmt.Errorf("duckdb: error opening db: %w", err)
	}

	return &DB{db: db, schema: make(map[string]map[string]string)}, nil
}

// LoadDataFromMapSlice создаёт таблицы набора данных и загружает в них строки.
func (d *DB) LoadDataFromMapSlice(
	ctx context.Context,
	sample models.Dataset,
) error {
	for table, data := range sample {
		err := d.createTableFromMap(ctx, table, data)
		if err != nil {
			return fmt.Errorf("duckdb: error creating table %s: %w", table, err)
		}

		err = d.InsertData(ctx, table, data)
		if err != nil {
			return fmt.Errorf(
				"duckdb: error inserting data into table %s: %w",
				table,
				err,
			)
		}
	}

	return nil
}

// ExecuteQuery выполняет SQL-запрос в DuckDB и возвращает строки как карты значений.
func (d *DB) ExecuteQuery(
	ctx context.Context,
	query string,
) ([]map[string]any, error) {
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf(
			"duckdb: error executing query %s: %w",
			query,
			err,
		)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("duckdb: error getting columns: %w", err)
	}

	var results []map[string]any

	for rows.Next() {
		values := make([]any, len(columns))

		valuePtrs := make([]any, len(columns))
		for i := range columns {
			valuePtrs[i] = &values[i]
		}

		if err = rows.Scan(valuePtrs...); err != nil {
			return nil, fmt.Errorf("duckdb: error scanning row: %w", err)
		}

		rowMap := make(map[string]any)

		for i, col := range columns {
			val := values[i]

			rowMap[col] = val
		}

		results = append(results, rowMap)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("duckdb: error iterating rows: %w", err)
	}

	return results, nil
}

// Close закрывает соединение с DuckDB.
func (d *DB) Close() error {
	return d.db.Close()
}

// InsertData добавляет строки в таблицу DuckDB с учётом её схемы.
func (d *DB) InsertData(
	ctx context.Context,
	table string,
	rows []map[string]any,
) error {
	if len(rows) == 0 {
		return nil
	}

	columns := make([]string, 0, len(rows[0]))

	for col := range d.schema[table] {
		columns = append(columns, col)
	}

	sort.Strings(columns)

	placeholders := make([]string, len(columns))
	for i := range placeholders {
		placeholders[i] = "?"
	}

	placeholderStr := "(" + strings.Join(placeholders, ", ") + ")"

	quotedColumns := make([]string, len(columns))
	for i, column := range columns {
		quotedColumns[i] = quoteIdentifier(column)
	}

	//nolint:gosec // Identifiers are quoted and escaped; row values use bind parameters.
	insertSQL := "INSERT INTO " + quoteIdentifier(
		table,
	) + " (" + strings.Join(
		quotedColumns,
		", ",
	) + ") VALUES "

	values := make([]any, 0, len(rows)*len(columns))
	placeholderRows := make([]string, len(rows))

	for i, row := range rows {
		for _, col := range columns {
			values = append(values, row[col])
		}

		placeholderRows[i] = placeholderStr
	}

	insertSQL += strings.Join(placeholderRows, ", ")

	_, err := d.db.ExecContext(ctx, insertSQL, values...)

	return err
}

// createTableFromMap создаёт таблицу DuckDB по полям и типам первой строки данных.
func (d *DB) createTableFromMap(
	ctx context.Context,
	table string,
	sample []map[string]any,
) error {
	colDefs := make([]string, 0, len(sample))
	schema := make(map[string]string)

	for _, record := range sample {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		for name, val := range record {
			if _, ok := schema[name]; ok {
				continue
			}

			t, err := duckType(val)
			if err != nil {
				return err
			}

			schema[name] = t
			colDefs = append(colDefs, quoteIdentifier(name)+" "+t)
		}
	}

	if len(colDefs) == 0 {
		return ErrCreateTableNoColumnInData
	}

	//nolint:gosec // Identifiers are quoted and escaped; column types come from duckType.
	query := "CREATE TABLE " + quoteIdentifier(
		table,
	) + " (" + strings.Join(
		colDefs,
		",",
	) + ")"

	_, err := d.db.ExecContext(ctx, query)
	if err != nil {
		return fmt.Errorf("duckdb: error creating table %s: %w", table, err)
	}

	d.schema[table] = schema

	return nil
}

// duckType сопоставляет тип Go с типом столбца DuckDB.
func duckType(v any) (string, error) {
	switch v.(type) {
	case int, int32:
		return "INTEGER", nil
	case int64:
		return "BIGINT", nil
	case float32:
		return "FLOAT", nil
	case float64:
		return "DOUBLE", nil
	case bool:
		return "BOOLEAN", nil
	case string:
		return "VARCHAR", nil
	case time.Time:
		return "TIMESTAMP", nil
	case []byte:
		return "BLOB", nil
	case nil:
		return "VARCHAR", nil
	default:
		return "", fmt.Errorf("unsupported type: %T", v)
	}
}

// quoteIdentifier экранирует имя таблицы или столбца для SQL DuckDB.
func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
