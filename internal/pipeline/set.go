package pipeline

import (
	"context"
	"encoding/json"
	"strings"

	"prism/internal/processor/duck"
)

func executeSet(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node

	var props struct {
		Tables  []string `json:"tables"`
		MatchBy string   `json:"match_by"`
	}

	failure := &NodeError{
		NodeID:  node.ID,
		Code:    "set_operation_failed",
		Message: "Проверьте соответствие столбцов. Нужны одинаковые скалярные типы DuckDB.",
	}

	err := json.Unmarshal(node.Properties, &props)
	if err != nil || len(props.Tables) != len(node.Inputs) {
		return nodeOutput{}, failure
	}

	sources, err := r.tableInputs(
		ctx,
		inputs,
		props.Tables,
		"invalid_set_inputs",
		failure,
	)
	if err != nil {
		return nodeOutput{}, err
	}

	out, err := r.session.SetOperation(
		ctx,
		physicalName(i),
		strings.TrimPrefix(node.Component, "xf."),
		props.MatchBy,
		sources,
	)
	if err != nil {
		return nodeOutput{}, failure
	}

	return singleOutput(node.EffectiveOutput(), out), nil
}

func (r *execution) tableInputs(
	ctx context.Context,
	inputs map[string]inputTable,
	tables []string,
	code string,
	failure *NodeError,
) ([]duck.SetInput, error) {
	sources := make([]duck.SetInput, len(tables))
	seen := make(map[int]bool)

	for j, alias := range tables {
		input := inputs[alias]
		if input.table == nil || seen[input.producer] {
			return nil, &NodeError{
				NodeID:  failure.NodeID,
				Code:    code,
				Message: "Выберите по одной таблице от каждого входного узла.",
			}
		}

		seen[input.producer] = true

		source, inputErr := r.physicalInput(ctx, alias, input)
		if inputErr != nil {
			return nil, failure
		}

		sources[j] = duck.SetInput{Source: source, Table: input.table}
	}

	return sources, nil
}
