package pipeline

import (
	"context"
	"encoding/json"

	"prism/internal/export/table"
)

func executeFields(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node
	fail := func(code, message string) (nodeOutput, error) {
		return nodeOutput{}, &NodeError{
			NodeID:  node.ID,
			Code:    code,
			Message: message,
		}
	}

	var props struct {
		Table   string   `json:"table"`
		Fields  []string `json:"fields"`
		Mapping []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"mapping"`
	}

	if err := json.Unmarshal(node.Properties, &props); err != nil {
		return fail("invalid_fields", "Проверьте таблицу и список полей.")
	}

	rename := node.Component == "xf.rename"
	if rename {
		props.Fields = make([]string, len(props.Mapping))
		for j, pair := range props.Mapping {
			props.Fields[j] = pair.From
		}
	}

	if len(props.Fields) == 0 {
		return fail("invalid_fields", "Укажите хотя бы одно поле.")
	}

	input := inputs[props.Table].table
	if input == nil {
		return fail("table_not_found", "На входе нет выбранной таблицы.")
	}

	positions := make(map[string]int, len(input.Columns))
	for index, column := range input.Columns {
		if _, ok := positions[column.Name]; ok {
			return fail(
				"duplicate_field",
				"Во входной таблице повторяются имена полей.",
			)
		}

		positions[column.Name] = index
	}

	selected := make([]bool, len(input.Columns))
	order := make([]int, 0, len(input.Columns))

	for _, name := range props.Fields {
		index, ok := positions[name]
		if !ok {
			return fail(
				"field_not_found",
				"В выбранной таблице нет указанного поля.",
			)
		}

		if selected[index] {
			return fail("duplicate_field", "Поле указано несколько раз.")
		}

		selected[index] = true
		if !rename && node.Component != "xf.dropcol" {
			order = append(order, index)
		}
	}

	if node.Component != "xf.project" {
		for index, used := range selected {
			if rename || !used {
				order = append(order, index)
			}
		}
	}

	if len(order) == 0 {
		return fail("empty_projection", "Нельзя удалить все поля таблицы.")
	}

	output := &table.Table{
		Columns: make([]table.Column, len(order)),
		Rows:    make([][]any, len(input.Rows)),
	}
	for j, index := range order {
		output.Columns[j] = input.Columns[index]
	}

	if rename {
		for _, pair := range props.Mapping {
			output.Columns[positions[pair.From]].Name = pair.To
		}

		// Проверяем результат после всех замен, чтобы разрешить обмен именами.
		clear(positions)

		for index, column := range output.Columns {
			if _, ok := positions[column.Name]; ok {
				return fail(
					"duplicate_field",
					"После переименования имена полей повторяются.",
				)
			}

			positions[column.Name] = index
		}
	}

	for k, row := range input.Rows {
		if err := ctx.Err(); err != nil {
			return nodeOutput{}, err
		}

		if len(row) != len(input.Columns) {
			return fail(
				"invalid_row_width",
				"Число значений в строке не совпадает с числом полей.",
			)
		}

		values := make([]any, len(order))
		for j, index := range order {
			values[j] = row[index]
		}

		output.Rows[k] = values
	}

	return singleOutput(node.EffectiveOutput(), output), nil
}
