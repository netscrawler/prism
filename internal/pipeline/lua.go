package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"support_bot/internal/export/table"
	"support_bot/internal/metrics"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/processor/lua"
)

type luaOutput struct {
	Name    string         `json:"name"`
	Columns []table.Column `json:"columns"`
}

type luaProperties struct {
	Script     string      `json:"script"`
	ScriptName string      `json:"script_name"`
	Outputs    []luaOutput `json:"outputs"`
}

func executeLua(
	ctx context.Context,
	r *execution,
	i int,
	_ map[string]inputTable,
) (_ nodeOutput, err error) {
	node := r.nodes[i]

	var props luaProperties

	if decodeErr := json.Unmarshal(
		node.node.Properties,
		&props,
	); decodeErr != nil {
		return nodeOutput{}, luaError(node.node.ID, decodeErr)
	}

	start := time.Now()
	label := "inline"

	if props.ScriptName != "" {
		label = secret.Redact(props.ScriptName)
	}

	defer func() {
		metrics.LuaDuration.WithLabelValues(label).
			Observe(time.Since(start).Seconds())

		if err != nil {
			failure := nodeExecutionError(ctx, node.node.ID, err)

			if nodeErr, ok := errors.AsType[*NodeError](failure); ok {
				metrics.LuaErrors.WithLabelValues(label, nodeErr.Code).Inc()
			}
		}
	}()

	script := props.Script
	if props.ScriptName != "" {
		script = r.scripts[props.ScriptName]
	}

	if script == "" {
		return nodeOutput{}, luaError(
			node.node.ID,
			errors.New("missing Lua script"),
		)
	}

	tables, err := lua.RunTables(ctx, script, node.result.Inputs, r.paramRow)
	if err != nil {
		return nodeOutput{}, luaError(node.node.ID, err)
	}

	if props.Outputs != nil && !matchesLuaOutputs(props.Outputs, tables) {
		return nodeOutput{}, &NodeError{
			NodeID: node.node.ID, Code: "lua_outputs_mismatch",
			Message: "Выходные таблицы Lua не совпадают с объявлением outputs.",
		}
	}

	return nodeOutput{tables: tables}, nil
}

func matchesLuaOutputs(
	outputs []luaOutput,
	tables map[string]*table.Table,
) bool {
	if len(outputs) != len(tables) {
		return false
	}

	seen := make(map[string]bool, len(outputs))
	for _, output := range outputs {
		data := tables[output.Name]
		if data == nil || seen[output.Name] {
			return false
		}

		seen[output.Name] = true
		if output.Columns == nil {
			continue
		}

		columns := make(map[string]table.Type, len(data.Columns))
		for _, column := range data.Columns {
			columns[column.Name] = column.Type
		}

		if len(output.Columns) != len(columns) {
			return false
		}

		for _, expected := range output.Columns {
			if actual, ok := columns[expected.Name]; !ok ||
				actual != expected.Type {
				return false
			}

			delete(columns, expected.Name)
		}
	}

	return true
}

func luaError(nodeID string, err error) *NodeError {
	return &NodeError{
		NodeID:  nodeID,
		Code:    "lua_failed",
		Message: "Не удалось выполнить Lua-преобразование.",
		cause:   err,
	}
}
