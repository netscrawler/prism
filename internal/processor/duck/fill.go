package duck

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"

	"prism/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

// FillRule заменяет NULL константой либо соседним значением в указанном порядке.
type FillRule struct {
	OrderRule

	Column   string  `json:"column"`
	Value    *string `json:"value"`
	Backward bool    `json:"-"`
}

var errFill = errors.New("duckdb: invalid fill")

// Fill меняет только пропуски выбранного поля и возвращает строки в исходном порядке.
func (s *Session) Fill(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule FillRule,
) (*table.Table, error) {
	index := slices.IndexFunc(
		input.Columns,
		func(c table.Column) bool { return c.Name == rule.Column },
	)
	if index < 0 || strings.ContainsRune(rule.Column, 0) ||
		(rule.Value == nil && len(rule.OrderBy) == 0) {
		return nil, errFill
	}

	relation := "memory.main." + quoteIdentifier(source)

	typ, err := s.comparableType(ctx, relation, input, index)
	if err != nil {
		return nil, err
	}

	column := quoteIdentifier(rule.Column)

	var (
		args  []driver.NamedValue
		query string
	)

	if rule.Value != nil {
		cast, value, valueErr := s.fillConstant(ctx, typ, *rule.Value)
		if valueErr != nil {
			return nil, valueErr
		}

		args = []driver.NamedValue{{Ordinal: 1, Value: value}}
		query = "SELECT * REPLACE (coalesce(" + column + ", " + cast + ") AS " + column + ") FROM " + relation
	} else {
		indexed, position := indexedRows(relation, input)

		order, orderErr := s.orderSQL(
			ctx,
			relation,
			position,
			input,
			rule.OrderRule,
		)
		if orderErr != nil {
			return nil, orderErr
		}

		fn, frame := "last_value", "UNBOUNDED PRECEDING AND CURRENT ROW"
		if rule.Backward {
			fn, frame = "first_value", "CURRENT ROW AND UNBOUNDED FOLLOWING"
		}

		expr := fn + "(" + column + " IGNORE NULLS) OVER (" + order + " ROWS BETWEEN " + frame + ")"

		query = "SELECT * EXCLUDE (" + position + ") REPLACE (" + expr + " AS " + column + ") FROM " + indexed + " ORDER BY " + position
	}

	result, err := s.materialize(
		ctx,
		name,
		query,
		nil,
		input.Columns[index].Type == table.String,
		args...)
	if err != nil {
		return nil, err
	}

	if len(result.Rows) != len(input.Rows) {
		return nil, errFill
	}

	// Регистрация в DuckDB может изменить точность полей, которых заполнение не касается.
	copy(result.Columns, input.Columns)

	for i, row := range input.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		value := result.Rows[i][index]
		copy(result.Rows[i], row)

		if row[index] == nil {
			result.Rows[i][index] = value
		}
	}

	return result, nil
}

// Проверяем представление в Prism даже на пустом входе, где COALESCE не вычисляется.
func (s *Session) fillConstant(
	ctx context.Context,
	typ, value string,
) (string, any, error) {
	casts, args, err := s.typedValues(ctx, typ, []string{value})
	if err != nil {
		return "", nil, err
	}

	switch typ {
	case typeBoolean:
		if value != "true" && value != "false" {
			return "", nil, errFill
		}

	case typeUBigInt:
		var n int64

		err = s.conn.QueryRowContext(ctx, "SELECT ?::UBIGINT::BIGINT", args[0]).
			Scan(&n)

	case inputTypes[table.Duration]:
		var interval duckdb.Interval

		err = s.conn.QueryRowContext(ctx, "SELECT CAST(? AS INTERVAL)", value).
			Scan(&interval)
		if err == nil {
			_, err = intervalDuration(interval)
		}
	}

	if err != nil {
		return "", nil, errFill
	}

	return casts[0], args[0], nil
}
