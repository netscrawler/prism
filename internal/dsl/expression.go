package dsl

import (
	"encoding/json/jsontext"
	"strconv"
)

// JSON Schema проверяет все варианты узла, в том числе рекурсивную ветку xf.addcol.
func expressionLimits(nodes []any) []FieldError {
	var issues []FieldError

	for i, raw := range nodes {
		expr, ok := schemaValue(raw, propertiesKey, "expression").(map[string]any)

		if !ok {
			continue
		}

		path := nodePath(i).AppendToken(propertiesKey).AppendToken("expression")
		size, deep := expressionSize(expr, path, 0)

		if deep != "" {
			issues = addIssue(
				issues,
				deep,
				"invalid_schema",
				"Допустимо не более 8 уровней операций.",
			)
		} else if size > 63 {
			issues = addIssue(
				issues,
				path,
				"invalid_schema",
				"Допустимо не более 63 элементов выражения.",
			)
		}
	}

	return issues
}

func expressionSize(
	expr map[string]any,
	path jsontext.Pointer,
	depth int,
) (int, jsontext.Pointer) {
	size := 1
	for _, key := range []string{"left", "right"} {
		child, ok := expr[key].(map[string]any)
		if !ok {
			continue
		}

		if depth >= 8 {
			return 0, path
		}

		n, deep := expressionSize(child, path.AppendToken(key), depth+1)
		if deep != "" {
			return 0, deep
		}

		size += n
	}

	return size, ""
}

// Из ошибок oneOf оставляем только выбранный вариант из схемы операндов.
func operandBranch(nodes []any, loc []string) (int, bool) {
	if len(loc) < 4 || loc[0] != nodesKey || loc[2] != propertiesKey {
		return 0, false
	}

	name := schemaValue(nodes, loc[1], componentKey)
	expression := name == "xf.addcol" && loc[3] == "expression"
	values := name == "xf.coalesce" && loc[3] == "values" && len(loc) == 5

	if !expression && !values {
		return 0, false
	}

	operand, ok := schemaValue(nodes, loc[1:]...).(map[string]any)
	if !ok {
		return -1, true
	}

	if _, ok := operand["column"]; ok {
		return 0, true
	}

	_, typed := operand["type"]
	_, literal := operand["value"]

	if typed || literal {
		return 1, true
	}

	if expression && len(operand) > 0 {
		return 2, true
	}

	return -1, true
}

func schemaValue(value any, path ...string) any {
	for _, token := range path {
		switch v := value.(type) {
		case map[string]any:
			value = v[token]
		case []any:
			i, err := strconv.Atoi(token)
			if err != nil || i < 0 || i >= len(v) {
				return nil
			}

			value = v[i]

		default:
			return nil
		}
	}

	return value
}
