package duck

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"

	"prism/internal/export/table"
)

// OrderRule задаёт порядок и необязательное число первых строк для отбора или пропуска.
type OrderRule struct {
	GroupBy []string   `json:"group_by"`
	OrderBy []OrderKey `json:"order_by"`
	// JSON Schema считает 2.0 и 2e0 целыми числами.
	Count *float64 `json:"count"`
	Rank  bool     `json:"-"`
	Skip  bool     `json:"-"`
}

// OrderKey определяет направление и положение NULL для одного поля.
type OrderKey struct {
	Column    string `json:"column"`
	Direction string `json:"direction"`
	Nulls     string `json:"nulls"`
}

var (
	errOrder      = errors.New("duckdb: invalid row order")
	directions    = map[string]string{"": "ASC", "asc": "ASC", "desc": "DESC"}
	nullPositions = map[string]string{
		"":      "LAST",
		"first": "FIRST",
		"last":  "LAST",
	}
)

// Order сохраняет порядок входа при совпадении ключей и при их отсутствии.
func (s *Session) Order(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule OrderRule,
) (*table.Table, error) {
	if rule.Count == nil && (rule.Skip || len(rule.OrderBy) == 0) {
		return nil, errOrder
	}

	if rule.Rank &&
		(rule.Count == nil || *rule.Count < 1 || len(rule.OrderBy) == 0) {
		return nil, errOrder
	}

	relation := "memory.main." + quoteIdentifier(source)
	indexed, position := indexedRows(relation, input)
	query := "SELECT * FROM " + indexed

	order, err := s.orderSQL(ctx, relation, position, input, rule)
	if err != nil {
		return nil, err
	}

	if rule.Count == nil {
		return s.materializeRows(ctx, name, input, position, query+order)
	}

	count := *rule.Count
	if !validRowNumber(count) {
		return nil, errOrder
	}

	switch {
	case rule.Rank:
		query += " QUALIFY row_number() OVER (" + order + ") <= ? ORDER BY " + position

	case rule.Skip:
		query += order + " OFFSET ?"
	default:
		query += order + " LIMIT ?"
	}

	return s.materializeRows(ctx, name, input, position, query, int64(count))
}

func (s *Session) orderSQL(
	ctx context.Context,
	relation, position string,
	input *table.Table,
	rule OrderRule,
) (string, error) {
	checkField := func(field string) error {
		index := slices.IndexFunc(
			input.Columns,
			func(c table.Column) bool { return c.Name == field },
		)
		if index < 0 || strings.ContainsRune(field, 0) {
			return errOrder
		}

		_, err := s.comparableType(ctx, relation, input, index)

		return err
	}

	parts := make([]string, 0, len(rule.OrderBy)+1)
	for _, key := range rule.OrderBy {
		direction := directions[key.Direction]
		nulls := nullPositions[key.Nulls]

		if direction == "" || nulls == "" {
			return "", errOrder
		}

		if err := checkField(key.Column); err != nil {
			return "", err
		}

		parts = append(
			parts,
			quoteIdentifier(key.Column)+" "+direction+" NULLS "+nulls,
		)
	}

	order := ""
	if len(parts) > 0 {
		if position != "" {
			parts = append(parts, position)
		}

		order = " ORDER BY " + strings.Join(parts, ", ")
	}

	if len(rule.GroupBy) > 0 {
		for _, field := range rule.GroupBy {
			if err := checkField(field); err != nil {
				return "", err
			}
		}

		order = "PARTITION BY " + quotedFields(rule.GroupBy) + order
	}

	return order, nil
}

func validRowNumber(n float64) bool {
	return n >= 0 && n <= math.MaxInt32 && n == math.Trunc(n)
}

// SampleRule задаёт размер выборки и зерно для повторяемого отбора.
type SampleRule struct {
	Count *float64 `json:"count"`
	Seed  float64  `json:"seed"`
}

// Sample выбирает позиции без возвращения и сохраняет исходный порядок строк.
func (s *Session) Sample(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule SampleRule,
) (*table.Table, error) {
	if rule.Count == nil || !validRowNumber(*rule.Count) ||
		!validRowNumber(rule.Seed) {
		return nil, errOrder
	}

	indexed, position := indexedRows(
		"memory.main."+quoteIdentifier(source),
		input,
	)
	query := "SELECT * FROM (SELECT * FROM " + indexed +
		" ORDER BY hash(concat(" + position + ", ':', ?)), " + position +
		" LIMIT ?) ORDER BY " + position

	return s.materializeRows(
		ctx,
		name,
		input,
		position,
		query,
		int64(rule.Seed),
		int64(*rule.Count),
	)
}
