package duck

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"prism/internal/export/table"
)

// WindowRule добавляет к каждой строке результат оконной операции.
type WindowRule struct {
	OrderRule

	Operation    string   `json:"-"`
	Offset       *float64 `json:"offset"`
	Buckets      *float64 `json:"buckets"`
	Func         string   `json:"func"`
	Column       string   `json:"column"`
	OutputColumn string   `json:"output_column"`
	Cumulative   bool     `json:"-"`
}

const (
	fullWindow  = " OVER (w ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING)"
	windowLimit = 100_000
)

var errWindow = errors.New("duckdb: invalid window")

// Window сохраняет порядок входа независимо от порядка вычисления окна.
func (s *Session) Window(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule WindowRule,
) (*table.Table, error) {
	if strings.TrimSpace(rule.OutputColumn) == "" ||
		strings.ContainsRune(rule.OutputColumn, 0) ||
		strings.ContainsRune(rule.Column, 0) ||
		((rule.Cumulative || rule.Operation != "") && len(rule.OrderBy) == 0) {
		return nil, errWindow
	}

	output := IdentifierKey(rule.OutputColumn)
	if slices.ContainsFunc(
		input.Columns,
		func(c table.Column) bool { return IdentifierKey(c.Name) == output },
	) {
		return nil, errWindow
	}

	relation := "memory.main." + quoteIdentifier(source)
	indexed, position := indexedRows(relation, input)

	tieBreaker := position
	if rule.Operation == "xf.rank" || rule.Operation == "xf.denserank" {
		// Исходная позиция разделила бы строки с одинаковыми ключами.
		tieBreaker = ""
	}

	order, err := s.orderSQL(ctx, relation, tieBreaker, input, rule.OrderRule)
	if err != nil {
		return nil, err
	}

	var typ string

	decimalText := rule.Operation == ""

	if rule.Column != "" {
		index := slices.IndexFunc(
			input.Columns,
			func(c table.Column) bool { return c.Name == rule.Column },
		)
		if index < 0 {
			return nil, errWindow
		}

		kind := input.Columns[index].Type
		// При регистрации временных значений DuckDB может потерять наносекунды.
		checkType := rule.Operation == "" || kind == table.DateTime ||
			kind == table.Duration
		if checkType && rule.Func != countFunc {
			typ, err = s.comparableType(ctx, relation, input, index)
			if err != nil {
				return nil, err
			}
		}

		decimalText = decimalText || kind == table.String
	}

	expr := rule.expression(typ, position)
	if expr == "" {
		return nil, errWindow
	}

	alias := quoteIdentifier(rule.OutputColumn)
	query := "SELECT * EXCLUDE (" + position + "), " + expr + " AS " + alias +
		" FROM " + indexed + " AS src WINDOW w AS (" + order + ")"

	if len(input.Rows) > windowLimit {
		query += " QUALIFY count(*)" + fullWindow + " <= 100000 OR error('window limit 100000')"
	}

	return s.materializeWindow(
		ctx,
		name,
		input,
		query+" ORDER BY src."+position,
		decimalText,
	)
}

func (s *Session) materializeWindow(
	ctx context.Context,
	name string,
	input *table.Table,
	query string,
	decimalText bool,
) (*table.Table, error) {
	result, err := s.materialize(ctx, name, query, nil, decimalText)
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

func (rule WindowRule) expression(typ, position string) string {
	switch rule.Operation {
	case "xf.rownum":
		return "row_number() OVER w"
	case "xf.rank":
		return "rank() OVER w"
	case "xf.denserank":
		return "dense_rank() OVER w"
	case "xf.ntile":
		if rule.Buckets == nil || !validRowNumber(*rule.Buckets) ||
			*rule.Buckets < 1 ||
			*rule.Buckets > windowLimit {
			return ""
		}

		return "ntile(" + strconv.Itoa(int(*rule.Buckets)) + ") OVER w"
	}

	if rule.Column == "" {
		return ""
	}

	col := quoteIdentifier(rule.Column)
	switch rule.Operation {
	case "xf.first":
		return "first_value(" + col + ")" + fullWindow
	case "xf.last":
		return "last_value(" + col + ")" + fullWindow
	case "xf.lead", "xf.lag":
		if rule.Offset == nil || !validRowNumber(*rule.Offset) ||
			*rule.Offset > windowLimit {
			return ""
		}

		fn := strings.TrimPrefix(rule.Operation, "xf.")
		offset := strconv.Itoa(int(*rule.Offset))

		return fn + "(" + col + ", " + offset + ") OVER w"

	case "":
		frame := fullWindow
		if rule.Cumulative {
			frame = " OVER (w ROWS BETWEEN UNBOUNDED PRECEDING AND CURRENT ROW)"
		}

		switch rule.Func {
		case countFunc, sumFunc, "avg", "min", "max":
			a := Aggregation{Func: rule.Func, Column: rule.Column}

			return a.expression(typ, position, frame)
		}
	}

	return ""
}
