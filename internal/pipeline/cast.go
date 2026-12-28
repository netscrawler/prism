package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"strings"

	"prism/internal/processor/duck"
)

func executeCast(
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
		Table   string          `json:"table"`
		Casts   []duck.CastRule `json:"casts"`
		OnError string          `json:"on_error"`
	}

	err := json.Unmarshal(node.Properties, &props)
	if err != nil || len(props.Casts) == 0 {
		return fail("invalid_fields", "Проверьте таблицу и список полей.")
	}

	input := inputs[props.Table]
	if input.table == nil {
		return fail("table_not_found", "На входе нет выбранной таблицы.")
	}

	// DuckDB не различает регистр ASCII, а правило обязано точно совпадать с именем.
	columns := input.table.Columns
	positions := make(map[string]int, len(columns))

	for index, column := range columns {
		key := strings.Map(lowerASCII, column.Name)
		if _, ok := positions[key]; ok {
			return fail(
				"duplicate_field",
				"Во входной таблице повторяются имена полей.",
			)
		}

		positions[key] = index
	}

	selected := make([]bool, len(columns))
	for j, rule := range props.Casts {
		index, ok := positions[strings.Map(lowerASCII, rule.Column)]
		if !ok || columns[index].Name != rule.Column {
			return fail(
				"field_not_found",
				"В выбранной таблице нет указанного поля.",
			)
		}

		if selected[index] {
			return fail("duplicate_field", "Поле указано несколько раз.")
		}

		selected[index] = true
		props.Casts[j].OnError = cmp.Or(rule.OnError, props.OnError, "null")
	}

	source, err := r.physicalInput(ctx, props.Table, input)
	if err != nil {
		return fail("cast_failed", "Не удалось подготовить входную таблицу.")
	}

	output, err := r.session.Cast(
		ctx,
		physicalName(i),
		source,
		props.Casts,
	)
	if err != nil {
		return fail(
			"cast_failed",
			"Не удалось изменить типы полей. Проверьте значения и настройки.",
		)
	}

	// При регистрации DuckDB сокращает длительности и время до микросекунд.
	// Для нетронутых полей оставляем исходное представление, включая точные суммы.
	for j, changed := range selected {
		if changed {
			continue
		}

		output.Columns[j] = columns[j]
	}

	for k, row := range input.table.Rows {
		if err := ctx.Err(); err != nil {
			return nodeOutput{}, err
		}

		for j, changed := range selected {
			if !changed {
				output.Rows[k][j] = row[j]
			}
		}
	}

	return singleOutput(node.EffectiveOutput(), output), nil
}
