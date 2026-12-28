package duck

import (
	"context"
	"errors"
	"strings"

	"prism/internal/export/table"
)

// DistinctRule задаёт ключи группы и приоритет полей при выборе строки.
type DistinctRule struct {
	Columns []string `json:"columns"`
	OrderBy []string `json:"order_by"`
}

var errDistinct = errors.New("duckdb: invalid distinct fields")

// Distinct выбирает минимальную строку группы, разрешая совпадения по всем полям.
func (s *Session) Distinct(
	ctx context.Context,
	name, source string,
	input *table.Table,
	rule DistinctRule,
) (*table.Table, error) {
	if len(rule.Columns) == 0 && len(rule.OrderBy) > 0 {
		return nil, errDistinct
	}

	relation := "memory.main." + quoteIdentifier(source)

	ties, err := s.distinctTies(ctx, relation, input)
	if err != nil {
		return nil, err
	}

	fields := make([]string, len(input.Columns))
	for i, c := range input.Columns {
		fields[i] = c.Name
	}

	keys := rule.Columns
	if len(keys) == 0 {
		keys = fields
	}

	on := quotedFields(keys)
	indexed, position := indexedRows(relation, input)
	order := quotedFields(fields)

	if len(rule.OrderBy) > 0 {
		order = on + ", " + quotedFields(rule.OrderBy) + ", " + order
	}

	order += ties + ", " + position
	// DISTINCT ON может вернуть представление ключа из другой строки группы.
	query := "SELECT * FROM " + indexed + " QUALIFY row_number() OVER (PARTITION BY " + on + " ORDER BY " + order + ") = 1 ORDER BY " + order

	return s.materializeRows(ctx, name, input, position, query)
}

func quotedFields(fields []string) string {
	quoted := make([]string, len(fields))
	for i, field := range fields {
		quoted[i] = quoteIdentifier(field)
	}

	return strings.Join(quoted, ", ")
}

func (s *Session) distinctTies(
	ctx context.Context,
	relation string,
	input *table.Table,
) (string, error) {
	var ties strings.Builder

	rows, err := s.conn.QueryContext(ctx, "DESCRIBE "+relation)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	for i := 0; rows.Next(); i++ {
		var (
			name, typ string
			discard   any
		)

		if err := rows.Scan(
			&name,
			&typ,
			&discard,
			&discard,
			&discard,
			&discard,
		); err != nil {
			return "", err
		}

		if i >= len(input.Columns) || name != input.Columns[i].Name ||
			comparisonGroup(typ) == "" ||
			!preciseTimes(typ, input, i) {
			return "", errDistinct
		}

		// При равенстве всех полей следующий SQL ещё различает месяц и 30 дней, +0 и -0.
		switch typ {
		case inputTypes[table.Duration]:
			ties.WriteString(", " + quoteIdentifier(name) + "::VARCHAR")
		case typeFloat, typeDouble:
			ties.WriteString(", signbit(" + quoteIdentifier(name) + ")")
		}
	}

	return ties.String(), rows.Err()
}
