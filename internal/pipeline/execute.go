package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"support_bot/internal/component"
	"support_bot/internal/export/table"
)

type inputTable struct {
	producer int
	table    *table.Table
}

func (r *execution) process(ctx context.Context) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		i, pending := r.next()
		if i == -1 {
			if pending {
				return errors.New("graph has a cycle")
			}

			return nil
		}

		inputs, err := r.inputs(i)
		if err != nil {
			r.nodes[i].result.Status = Failed

			return err
		}

		// Lua, проверки и выходы будут исполнены в S2.4/S2.5.
		// Без результата Lua потомки не готовы, но независимые ветки выполняются.
		if inputs == nil {
			r.nodes[i].result.Status = Blocked

			continue
		}

		if err := r.execute(ctx, i, inputs); err != nil {
			return err
		}
	}
}

func (r *execution) next() (int, bool) {
	pending := false
	for i, node := range r.nodes {
		if node.result.Status != Pending {
			continue
		}

		pending = true

		wait := slices.ContainsFunc(node.inputs, func(input int) bool {
			return r.nodes[input].result.Status == Pending
		})

		if !wait {
			return i, true
		}
	}

	return -1, pending
}

// DuckDB сравнивает идентификаторы без учёта регистра ASCII.
func lowerASCII(r rune) rune {
	if 'A' <= r && r <= 'Z' {
		return r + ('a' - 'A')
	}

	return r
}

func (r *execution) inputs(i int) (map[string]inputTable, error) {
	node := r.nodes[i]
	for _, input := range node.inputs {
		status := r.nodes[input].result.Status
		if status == Blocked ||
			status == Deferred && r.nodes[input].kind == component.Transform {
			return nil, nil //nolint:nilnil // Отложенному преобразованию ещё не присвоены таблицы.
		}
	}

	inputs := make(map[string]inputTable)
	producers := make(map[string]int)

	node.result.Inputs = make(map[string]*table.Table)

	for _, input := range node.inputs {
		producer := r.nodes[input]
		for name, data := range producer.result.Tables {
			key := name
			if node.node.Component == "xf.sql" {
				key = strings.Map(lowerASCII, name)
			}

			if previous, ok := producers[key]; ok {
				message := fmt.Sprintf(
					"Совпали имена таблиц узлов %q и %q.",
					r.nodes[previous].node.ID,
					producer.node.ID,
				)

				return nil, &NodeError{
					NodeID:  node.node.ID,
					Code:    "table_name_conflict",
					Message: message,
				}
			}

			producers[key] = input
			inputs[name] = inputTable{producer: input, table: data}
			node.result.Inputs[name] = data
		}
	}

	return inputs, nil
}

func (r *execution) execute(
	ctx context.Context,
	i int,
	inputs map[string]inputTable,
) error {
	node := r.nodes[i]
	exec, found := r.runner.executors[node.node.Component]

	if !found {
		node.result.Status = Deferred

		return nil
	}

	output, err := exec(ctx, r, i, inputs)
	if err != nil {
		node.result.Status = Failed

		return err
	}

	node.result.Tables = map[string]*table.Table{
		node.node.EffectiveOutput(): output,
	}
	node.result.Status = Succeeded

	return nil
}

func physicalName(index int) string {
	return "__report_node_" + strconv.Itoa(index)
}

func executeSQL(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (*table.Table, error) {
	node := r.nodes[i].node

	var props struct {
		SQL string `json:"sql"`
	}

	if err := json.Unmarshal(node.Properties, &props); err != nil {
		return nil, sqlError(node.ID, err)
	}

	views := make(map[string]string, len(inputs))
	for _, alias := range slices.Sorted(maps.Keys(inputs)) {
		input := inputs[alias]
		name := physicalName(input.producer)

		views[alias] = name

		if r.nodes[input.producer].kind == component.Source {
			if err := r.session.Register(ctx, name, input.table); err != nil {
				return nil, sqlError(node.ID, err)
			}
		}
	}

	output, err := r.session.MaterializeWithViews(
		ctx,
		physicalName(i),
		props.SQL,
		views,
	)
	if err != nil {
		return nil, sqlError(node.ID, err)
	}

	return output, nil
}

func sqlError(nodeID string, err error) *NodeError {
	return &NodeError{
		NodeID:  nodeID,
		Code:    "sql_failed",
		Message: "Не удалось выполнить SQL-преобразование.",
		cause:   err,
	}
}
