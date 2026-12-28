package duck

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"prism/internal/export/table"
)

// SetInput связывает физическую таблицу с её схемой и исходными значениями времени.
type SetInput struct {
	Source string
	Table  *table.Table
}

var errSet = errors.New("duckdb: incompatible set inputs")

// SetOperation сопоставляет полные строки в порядке заданных входов.
func (s *Session) SetOperation(
	ctx context.Context,
	name, operation, matchBy string,
	inputs []SetInput,
) (*table.Table, error) {
	byPosition := matchBy == "position"
	if len(inputs) < 2 || len(inputs) > 3 ||
		(matchBy != "" && matchBy != "name" && !byPosition) {
		return nil, errSet
	}

	const firstOccurrence = " ORDER BY min(row(u.src, u.pos))"

	var suffix string

	switch operation {
	case "unionall":
		suffix = " ORDER BY u.src, u.pos"
	case "union":
		suffix = " GROUP BY ALL" + firstOccurrence
	case "intersect":
		suffix = " GROUP BY ALL HAVING count(DISTINCT u.src) = " +
			strconv.Itoa(len(inputs)) + firstOccurrence

	case "except":
		suffix = " GROUP BY ALL HAVING max(u.src) = 0" + firstOccurrence
	default:
		return nil, errSet
	}

	// Внутренние имена изолируют позиции от одноимённых полей пользователя.
	positions := make(map[string]int)

	var types, output []string

	parts := make([]string, len(inputs))

	for i, input := range inputs {
		if input.Table == nil || len(joinFields(input.Table)) == 0 {
			return nil, errSet
		}

		if byPosition &&
			len(input.Table.Columns) != len(inputs[0].Table.Columns) {
			return nil, errSet
		}

		relation := "memory.main." + quoteIdentifier(input.Source)
		fields := []string{
			strconv.Itoa(i) + " AS src",
			"row_number() OVER () AS pos",
		}

		for j, c := range input.Table.Columns {
			typ, err := s.comparableType(ctx, relation, input.Table, j)
			if err != nil {
				return nil, err
			}

			key := IdentifierKey(c.Name)
			if byPosition {
				key = strconv.Itoa(j)
			}

			index, known := positions[key]
			if !known {
				if i > 0 &&
					(operation == "intersect" || operation == "except") {
					return nil, errSet
				}

				index = len(output)
				positions[key] = index

				types = append(types, typ)
				output = append(
					output,
					"c"+strconv.Itoa(index)+" AS "+quoteIdentifier(c.Name),
				)
			} else if types[index] != typ {
				return nil, errSet
			}

			fields = append(
				fields,
				quoteIdentifier(c.Name)+" AS c"+strconv.Itoa(index),
			)
		}

		parts[i] = "SELECT " + strings.Join(fields, ", ") + " FROM " + relation
	}

	rows := strings.Join(parts, " UNION ALL BY NAME ")
	query := "SELECT " + strings.Join(
		output,
		", ",
	) + " FROM (" + rows + ") u" + suffix

	return s.materialize(ctx, name, query, nil, true)
}
