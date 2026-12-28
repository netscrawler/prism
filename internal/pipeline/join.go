package pipeline

import (
	"context"
	"encoding/json"
	"fmt"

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
	case componentCrossJoin:
		const maxRows = 100_000

		a, b := len(left.table.Rows), len(right.table.Rows)
		if b != 0 && a > maxRows/b {
			return nodeOutput{}, &NodeError{
				NodeID: node.ID,
				Code:   "cross_join_limit",
				Message: fmt.Sprintf(
					"Число пар (%d × %d) превышает 100 000 строк. Сократите входные таблицы.",
					a,
					b,
				),
			}
		}

		props.Cross = true
		failure.Message = "Не удалось получить все пары строк. Проверьте, что имена полей двух таблиц различаются."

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
