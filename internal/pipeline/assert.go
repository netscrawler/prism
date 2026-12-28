package pipeline

import (
	"context"
	"encoding/json"
	"errors"

	"prism/internal/pkg/secret"
	"prism/internal/processor/duck"
)

func executeAssert(
	ctx context.Context,
	r *execution,
	i int,
	inputs map[string]inputTable,
) (nodeOutput, error) {
	node := r.nodes[i].node

	var props struct {
		SQL    string `json:"sql"`
		OnFail string `json:"on_fail"`
	}

	if err := json.Unmarshal(node.Properties, &props); err != nil {
		return nodeOutput{}, sqlError(node.ID, err)
	}

	result, err := r.query(ctx, i, inputs, props.SQL)
	if err != nil {
		return nodeOutput{}, sqlError(node.ID, err)
	}

	if len(result.Rows) != 1 {
		return nodeOutput{}, sqlError(
			node.ID,
			errors.New("qa.assert must return exactly one row"),
		)
	}

	message := "Проверка данных не пройдена."

	var passed, hasOK bool

	for col, column := range result.Columns {
		switch duck.IdentifierKey(column.Name) {
		case "ok":
			passed, hasOK = result.Rows[0][col].(bool)
		case "message":
			if text, ok := result.Rows[0][col].(string); ok && text != "" {
				message = secret.Redact(text)
			}
		}
	}

	if !hasOK {
		return nodeOutput{}, sqlError(
			node.ID,
			errors.New("qa.assert must return a boolean ok"),
		)
	}

	if passed {
		return nodeOutput{}, nil
	}

	if props.OnFail == "warn" {
		return nodeOutput{warning: message}, nil
	}

	return nodeOutput{}, &NodeError{
		NodeID:  node.ID,
		Code:    "assertion_failed",
		Message: message,
	}
}
