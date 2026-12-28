package pipeline

import (
	"context"
	"encoding/json"

	"prism/internal/processor/duck"
)

func executeJoin(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node

	var props struct {
		duck.JoinRule

		LeftTable  string `json:"left_table"`
		RightTable string `json:"right_table"`
	}

	failure := &NodeError{
		NodeID:  node.ID,
		Code:    "join_failed",
		Message: "Не удалось соединить таблицы. Проверьте имена полей, типы ключей и совпадения имён в результате.",
	}
	if err := json.Unmarshal(node.Properties, &props); err != nil {
		return nodeOutput{}, failure
	}

	left, right := inputs[props.LeftTable], inputs[props.RightTable]
	if left.table == nil || right.table == nil ||
		left.producer == right.producer {
		return nodeOutput{}, &NodeError{
			NodeID:  node.ID,
			Code:    "invalid_join_inputs",
			Message: "Выберите по одной таблице от каждого из двух входных узлов.",
		}
	}

	switch node.Component {
	case componentLookup:
		props.JoinType = "left"
	case componentSemi:
		props.JoinType = "semi"
	case componentAnti:
		props.JoinType = "anti"
	}

	leftSource, err := r.physicalInput(ctx, props.LeftTable, left)
	if err != nil {
		return nodeOutput{}, failure
	}

	rightSource, err := r.physicalInput(ctx, props.RightTable, right)
	if err != nil {
		return nodeOutput{}, failure
	}

	out, err := r.session.Join(
		ctx,
		physicalName(i),
		leftSource,
		rightSource,
		left.table,
		right.table,
		props.JoinRule,
	)
	if err != nil {
		return nodeOutput{}, failure
	}

	return singleOutput(node.EffectiveOutput(), out), nil
}
