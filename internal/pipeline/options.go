package pipeline

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"time"

	"support_bot/internal/export/table"
	"support_bot/internal/params"
)

const (
	parameterOptionsLimit = 1000
)

func (r *execution) parameterOptions(
	ctx context.Context, source *params.OptionsFrom,
) ([]any, error) {
	index := slices.IndexFunc(r.nodes, func(node graphNode) bool {
		return node.node.ID == source.Node
	})
	node := r.nodes[index]
	data := node.result.Tables[source.Table]

	if source.Table == "" && len(node.result.Tables) == 1 {
		for _, table := range node.result.Tables {
			data = table
		}
	}

	invalidColumn := &NodeError{
		NodeID: source.Node, Code: "invalid_options_column",
		Message: "Нет колонки для вариантов параметра.",
	}
	if data == nil {
		return nil, invalidColumn
	}

	column := slices.IndexFunc(data.Columns, func(column table.Column) bool {
		return column.Name == source.Field
	})
	if column < 0 {
		return nil, invalidColumn
	}

	if node.node.Component == componentSQL {
		selected, err := r.session.DistinctOptions(
			ctx,
			physicalName(index),
			source.Field,
		)
		if err != nil {
			return nil, sqlError(source.Node, err)
		}

		data, column = selected, 0
	}

	unique := make(map[any]struct{})
	for _, row := range data.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		switch value := table.ValueKey(row[column]).(type) {
		case nil:
			continue
		case string, int64, bool, time.Time:
			unique[value] = struct{}{}
		case float64:
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return nil, invalidColumn
			}

			unique[value] = struct{}{}

		default:
			return nil, invalidColumn
		}
	}

	options := slices.SortedFunc(maps.Keys(unique), compareOptions)
	if options == nil {
		return []any{}, nil
	}

	options = options[:min(parameterOptionsLimit, len(options))]
	if data.Columns[column].Type == table.Date {
		for i, value := range options {
			date, ok := value.(time.Time)
			if !ok {
				return nil, invalidColumn
			}

			options[i] = date.Format(time.DateOnly)
		}
	}

	return options, nil
}

//nolint:errcheck // Значения получены из одной типизированной колонки.
func compareOptions(left, right any) int {
	switch left := left.(type) {
	case string:
		return cmp.Compare(left, right.(string))
	case int64:
		return cmp.Compare(left, right.(int64))
	case float64:
		return cmp.Compare(left, right.(float64))
	case time.Time:
		return left.Compare(right.(time.Time))
	case bool:
		if left == right.(bool) {
			return 0
		}

		if left {
			return 1
		}

		return -1

	default:
		return 0
	}
}
