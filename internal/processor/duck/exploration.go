package duck

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

var ErrInvalidSQL = errors.New("invalid exploration SQL")

// ReadSQL читает типизированный результат, не оставляя промежуточную таблицу.
func (s *Session) ReadSQL(
	ctx context.Context,
	query string,
	params map[string]string,
	limit int64,
) (*table.Table, bool, error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback() //nolint:errcheck // Промежуточная таблица живёт только в транзакции.

	const target = "memory.main.__prism_sql_read"

	created, err := s.LocalCommand(
		ctx,
		"CREATE TABLE "+target+" AS "+query,
		params,
	)
	if err != nil {
		return nil, false, err
	}

	// Делаем проекции типов только для выдаваемых строк.
	n, ok := created.Rows[0][0].(int64)
	if !ok {
		return nil, false, errors.New("unexpected DuckDB row count")
	}

	relation := fmt.Sprintf("(SELECT * FROM %s LIMIT %d)", target, limit)
	data, err := readTable(ctx, tx, relation, decimalExact)

	return data, n > limit, err
}

// LocalCommand выполняет одну проверенную команду с именованными параметрами.
func (s *Session) LocalCommand(
	ctx context.Context,
	query string,
	params map[string]string,
) (*table.Table, error) {
	var result *table.Table

	err := s.conn.Raw(func(conn any) error {
		// PrepareContext может исполнить предшествующие операторы во время подготовки.
		db, ok := conn.(*duckdb.Conn)
		if !ok {
			return errors.New("unexpected DuckDB connection")
		}

		stmt, err := db.Prepare(query)
		if err != nil {
			return ErrInvalidSQL
		}
		defer stmt.Close()

		prepared, ok := stmt.(*duckdb.Stmt)
		if !ok {
			return errors.New("unexpected DuckDB statement")
		}

		args := make([]driver.NamedValue, prepared.NumInput())

		for i := range args {
			name, paramErr := prepared.ParamName(i + 1)
			if paramErr != nil {
				return paramErr
			}

			value, ok := params[name]
			if !ok {
				return ErrInvalidSQL
			}

			args[i] = driver.NamedValue{Name: name, Value: value}
		}

		kind, err := prepared.StatementType()
		if err != nil {
			return err
		}

		switch kind {
		case duckdb.STATEMENT_TYPE_EXPLAIN:
			rows, err := prepared.QueryContext(ctx, args)
			if err != nil {
				return err
			}
			defer rows.Close()

			result = &table.Table{
				Columns: []table.Column{
					{Name: "explain_key", Type: table.String},
					{Name: "explain_value", Type: table.String},
				},
			}
			for {
				row := make([]driver.Value, 2)
				if err := rows.Next(row); err != nil {
					if errors.Is(err, io.EOF) {
						return nil
					}

					return err
				}

				result.Rows = append(result.Rows, []any{row[0], row[1]})
			}

		case duckdb.STATEMENT_TYPE_CREATE,
			duckdb.STATEMENT_TYPE_INSERT,
			duckdb.STATEMENT_TYPE_DELETE,
			duckdb.STATEMENT_TYPE_UPDATE:
			r, err := prepared.ExecContext(ctx, args)
			if err != nil {
				return err
			}

			count, err := r.RowsAffected()
			if err != nil {
				return err
			}

			result = &table.Table{
				Columns: []table.Column{
					{Name: "affected_rows", Type: table.Integer},
				},
				Rows: [][]any{{count}},
			}

			return nil

		default:
			return ErrInvalidSQL
		}
	})

	return result, err
}
