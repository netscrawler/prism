package duck

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"prism/internal/export/table"
)

// GroupRule задаёт ключи и показатели в порядке вывода.
type GroupRule struct {
	Subtotals    string        `json:"-"` // rollup или cube для подытогов.
	GroupBy      []string      `json:"group_by"`
	Aggregations []Aggregation `json:"aggregations"`
}

// Aggregation без Column допустима только для подсчёта строк.
type Aggregation struct {
	Func     string   `json:"func"`
	Column   string   `json:"column"`
	Output   string   `json:"output"`
	Quantile *float64 `json:"-"` // Только для узла xf.approx.quantile.
}

const (
	countFunc    = "count"
	sumFunc      = "sum"
	quantileFunc = "approx_quantile"
)

var errGroup = errors.New("duckdb: invalid grouping")

// GroupBy упорядочивает группы и значения внутри них по позиции во входной таблице.
func (s *Session) GroupBy(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule GroupRule,
) (*table.Table, error) {
	if len(rule.Aggregations) == 0 {
		return nil, errGroup
	}

	relation := "memory.main." + quoteIdentifier(source)
	indexed, position := indexedRows(relation, input)
	types := make(map[string]string)
	fieldType := func(field string, countOnly bool) (string, error) {
		if typ, ok := types[field]; ok || field == "" {
			return typ, nil
		}

		i := slices.IndexFunc(
			input.Columns,
			func(c table.Column) bool { return c.Name == field },
		)
		if i < 0 || strings.ContainsRune(field, 0) {
			return "", errGroup
		}

		// Для count достаточно отличить NULL, даже если поле содержит список.
		if countOnly {
			return "", nil
		}

		typ, err := s.comparableType(ctx, relation, input, i)

		types[field] = typ

		return typ, err
	}
	seen := make(map[string]bool)

	if rule.Subtotals != "" {
		if (rule.Subtotals != "rollup" && rule.Subtotals != "cube") ||
			len(rule.GroupBy) == 0 || len(rule.GroupBy) > 6 {
			return nil, errGroup
		}

		seen["grouping_id"] = true
	}

	addName := func(field string) bool {
		key := IdentifierKey(field)
		if seen[key] || strings.TrimSpace(field) == "" ||
			strings.ContainsRune(field, 0) {
			return false
		}

		seen[key] = true

		return true
	}
	selections := make([]string, 0, len(rule.GroupBy)+len(rule.Aggregations))

	for _, key := range rule.GroupBy {
		if !addName(key) {
			return nil, errGroup
		}

		if _, err := fieldType(key, false); err != nil {
			return nil, err
		}

		selections = append(selections, quoteIdentifier(key))
	}

	keys := quotedFields(rule.GroupBy)

	for _, a := range rule.Aggregations {
		if !addName(a.Output) {
			return nil, errGroup
		}

		typ, err := fieldType(a.Column, a.Func == countFunc)
		if err != nil {
			return nil, err
		}

		expr := a.expression(typ, position, "")
		if expr == "" {
			return nil, errGroup
		}

		if a.Func == quantileFunc {
			if err := s.checkQuantileLimits(
				ctx,
				relation,
				keys,
				len(input.Rows),
			); err != nil {
				return nil, err
			}
		}

		selections = append(selections, expr+" AS "+quoteIdentifier(a.Output))
	}

	order := "min(" + position + ")"
	group := keys

	if rule.Subtotals != "" {
		mask := "GROUPING_ID(" + keys + ")"

		selections = append(selections, mask+" AS grouping_id")
		group = rule.Subtotals + "(" + keys + ")" +
			" QUALIFY count(*) OVER () <= 100000 OR error('subtotal limit 100000')"
		order = mask + ", " + order
	}

	query := "SELECT " + strings.Join(selections, ", ") + " FROM " + indexed
	if group != "" {
		query += " GROUP BY " + group + " ORDER BY " + order
	}

	return s.materialize(ctx, name, query, nil, true)
}

func (a Aggregation) expression(typ, position, window string) string {
	if a.Column == "" {
		if a.Func == countFunc {
			return "count(*)"
		}

		return ""
	}

	col := quoteIdentifier(a.Column)
	switch a.Func {
	case "count_distinct":
		return "count(DISTINCT " + col + ")"
	case sumFunc, "avg", quantileFunc:
		kind, _, err := outputType(typ, "")
		if err != nil || (kind != table.Integer && kind != table.Number) {
			return ""
		}

		if a.Func == quantileFunc {
			if a.Quantile == nil || !(*a.Quantile >= 0 && *a.Quantile <= 1) {
				return ""
			}

			level := strconv.FormatFloat(*a.Quantile, 'g', -1, 64)

			return quantileFunc + "(" + col + "::DOUBLE, " + level + ")"
		}

		// DuckDB расширяет целую сумму до HUGEINT, который при чтении округляется через DOUBLE.
		if a.Func == sumFunc &&
			(kind == table.Integer || typ == typeHugeInt || typ == typeUHugeInt) {
			return "sum(" + col + ")" + window + "::BIGINT"
		}

	case "first", "last", "array_agg":
		col += " ORDER BY " + position
	case countFunc, "approx_count_distinct", "min", "max":
	default:
		return ""
	}

	return a.Func + "(" + col + ")" + window
}

// Проверяем обе границы до выделения состояний T-Digest по группам.
func (s *Session) checkQuantileLimits(
	ctx context.Context,
	relation, keys string,
	rows int,
) error {
	const (
		maxRows   = 100_000
		maxGroups = 10_000
	)

	if keys == "" {
		if rows > maxRows {
			return errGroup
		}

		return nil
	}

	if rows <= maxGroups {
		return nil
	}

	query := "SELECT count(*), max(n) FROM (SELECT count(*) AS n FROM " + relation + " GROUP BY " + keys + ")"

	var groups, largest int

	if err := s.conn.QueryRowContext(ctx, query).
		Scan(&groups, &largest); err != nil {
		return err
	}

	if groups > maxGroups || largest > maxRows {
		return errGroup
	}

	return nil
}
