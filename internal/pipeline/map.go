package pipeline

import (
	"context"
	"encoding/json"

	"prism/internal/processor/duck"
)

func executeMap(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node
	failure := &NodeError{
		NodeID:  node.ID,
		Code:    "map_failed",
		Message: "Не удалось сопоставить поля. Проверьте имена полей и типы ключей.",
	}

	var rule duck.MapRule

	err := json.Unmarshal(node.Properties, &rule)
	if err != nil || len(rule.Lookups)+1 != len(node.Inputs) {
		return nodeOutput{}, failure
	}

	tables := []string{rule.MainTable}
	for _, lookup := range rule.Lookups {
		tables = append(tables, lookup.Table)
	}

	sources, err := r.tableInputs(
		ctx,
		inputs,
		tables,
		"invalid_map_inputs",
		failure,
	)
	if err != nil {
		return nodeOutput{}, err
	}

	out, err := r.session.Map(ctx, physicalName(i), sources, rule)
	if err != nil {
		return nodeOutput{}, failure
	}

	return singleOutput(node.EffectiveOutput(), out), nil
}
