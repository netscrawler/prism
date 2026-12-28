package duck

import (
	"context"
	"strconv"
	"strings"

	"prism/internal/export/table"
)

// MapRule задаёт основную таблицу, связи справочников и проекцию результата.
type MapRule struct {
	MainTable string      `json:"main_table"`
	Lookups   []MapLookup `json:"lookups"`
	Fields    []MapField  `json:"fields"`
}

// MapLookup связывает справочник только с основной таблицей.
type MapLookup struct {
	JoinRule

	Table string `json:"table"`
}

// MapField выбирает исходное поле по таблице до переименования.
type MapField struct {
	Table string `json:"table"`
	Field string `json:"field"`
	Name  string `json:"name"`
}

// Map выводит все комбинации совпадений в порядке основной таблицы и справочников.
func (s *Session) Map(
	ctx context.Context,
	name string,
	inputs []SetInput,
	rule MapRule,
) (*table.Table, error) {
	if len(inputs) != 1+len(rule.Lookups) || len(rule.Lookups) > 3 ||
		len(rule.Fields) == 0 {
		return nil, errJoin
	}

	sides := make(map[string]joinSide, len(inputs))
	order := make([]string, len(inputs))

	var from string

	for i, input := range inputs {
		if input.Table == nil {
			return nil, errJoin
		}

		alias := "t" + strconv.Itoa(i)
		side := newJoinSide(input.Source, alias, input.Table)

		order[i] = alias + "." + side.position

		if i == 0 {
			sides[rule.MainTable] = side
			from = side.rows

			continue
		}

		lookup := rule.Lookups[i-1]
		if _, duplicate := sides[lookup.Table]; duplicate {
			return nil, errJoin
		}

		sides[lookup.Table] = side

		kind := "LEFT"

		switch lookup.JoinType {
		case "", "left":
		case "inner":
			kind = "INNER"
		default:
			return nil, errJoin
		}

		cond, err := s.joinOn(ctx, sides[rule.MainTable], side, lookup.Keys)
		if err != nil {
			return nil, err
		}

		from += " " + kind + " JOIN " + side.rows + " ON " + cond.sql
	}

	seen := make(map[string]bool, len(rule.Fields))
	fields := make([]string, len(rule.Fields))

	for i, f := range rule.Fields {
		side := sides[f.Table]
		index, ok := side.fields[f.Field]
		key := IdentifierKey(f.Name)

		if !ok || seen[key] || strings.TrimSpace(f.Name) == "" ||
			strings.ContainsRune(f.Name, 0) {
			return nil, errJoin
		}

		seen[key] = true

		typ := side.table.Columns[index].Type

		if typ == table.DateTime || typ == table.Duration {
			if _, err := s.comparableType(
				ctx,
				side.relation,
				side.table,
				index,
			); err != nil {
				return nil, err
			}
		}

		fields[i] = side.alias + "." + quoteIdentifier(f.Field) +
			" AS " + quoteIdentifier(f.Name)
	}

	query := "SELECT " + strings.Join(fields, ", ") +
		" FROM " + from + " ORDER BY " + strings.Join(order, ", ")

	return s.materialize(ctx, name, query, nil, true)
}
