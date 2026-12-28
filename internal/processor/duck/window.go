package duck

import (
	"context"
	"errors"
	"slices"
	"strings"

	"prism/internal/export/table"
)

// WindowRule добавляет к каждой строке итог всей группы или её части до текущей строки.
type WindowRule struct {
	OrderRule

	Func         string `json:"func"`
	Column       string `json:"column"`
	OutputColumn string `json:"output_column"`
	Cumulative   bool   `json:"-"`
}

var errWindow = errors.New("duckdb: invalid window")

// Window сохраняет порядок входа независимо от порядка вычисления итога.
func (s *Session) Window(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule WindowRule,
) (*table.Table, error) {
	if strings.TrimSpace(rule.OutputColumn) == "" ||
		strings.ContainsRune(rule.OutputColumn, 0) ||
		strings.ContainsRune(rule.Column, 0) ||
		rule.Column == "" ||
		(rule.Cumulative && len(rule.OrderBy) == 0) {
		return nil, errWindow
	}

	output := IdentifierKey(rule.OutputColumn)
	if slices.ContainsFunc(
		input.Columns,
		func(c table.Column) bool { return IdentifierKey(c.Name) == output },
	) {
		return nil, errWindow
	}

	index := slices.IndexFunc(
		input.Columns,
		func(c table.Column) bool { return c.Name == rule.Column },
	)
	if index < 0 {
		return nil, errWindow
	}

	relation := "memory.main." + quoteIdentifier(source)
	indexed, position := indexedRows(relation, input)

	order, err := s.orderSQL(ctx, relation, position, input, rule.OrderRule)
	if err != nil {
		return nil, err
	}

	var typ string

	switch rule.Func {
	case countFunc:
	case sumFunc, "avg", "min", "max":
		typ, err = s.comparableType(ctx, relation, input, index)
		if err != nil {
			return nil, err
		}

	default:
		return nil, errWindow
	}

	const full = " OVER (w ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING)"

	frame := full

	if rule.Cumulative {
		frame = " OVER (w ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)"
	}

	a := Aggregation{Func: rule.Func, Column: rule.Column}
	expr := a.expression(typ, position, frame)

	if expr == "" {
		return nil, errWindow
	}

	alias := quoteIdentifier(rule.OutputColumn)
	query := "SELECT * EXCLUDE (" + position + "), " + expr + " AS " + alias +
		" FROM " + indexed + " AS src WINDOW w AS (" + order + ")"

	if len(input.Rows) > 100000 {
		query += " QUALIFY count(*)" + full + " <= 100000 OR error('window limit 100000')"
	}

	result, err := s.materialize(
		ctx,
		name,
		query+" ORDER BY src."+position,
		nil,
		true,
	)
	if err != nil {
		return nil, err
	}

	if len(result.Rows) != len(input.Rows) {
		return nil, errWindow
	}

	// Регистрация в DuckDB может изменить точность исходных полей.
	copy(result.Columns, input.Columns)

	for i, row := range input.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		copy(result.Rows[i], row)
	}

	return result, nil
}
