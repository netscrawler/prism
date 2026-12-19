package dsl

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"regexp"
)

var branchNodeID = regexp.MustCompile(NodeIDPattern)

// PreviewBranch выделяет цель и предков в исходном порядке. Индексы переводят
// пути из проверки проекции [ValidateBranch] обратно в документ редактора.
func PreviewBranch(
	raw []byte,
	target string,
) ([]byte, []int, ValidationResult) {
	// Эти поля известны в DSL v2, но не участвуют в предпросмотре ветки.
	type Settings struct {
		Active     jsontext.Value `json:"active,omitzero"`
		Dedup      jsontext.Value `json:"dedup,omitzero"`
		History    jsontext.Value `json:"history,omitzero"`
		Live       jsontext.Value `json:"live,omitzero"`
		Recipients jsontext.Value `json:"recipients,omitzero"`
		Crons      jsontext.Value `json:"crons,omitzero"`
	}

	var draft struct {
		Settings

		SchemaVersion int              `json:"schema_version"`
		Name          string           `json:"name"`
		Title         string           `json:"title"`
		Evaluation    string           `json:"evaluation"`
		UsesPeriod    jsontext.Value   `json:"uses_period,omitzero"`
		DefaultPeriod jsontext.Value   `json:"default_period,omitzero"`
		Parameters    jsontext.Value   `json:"parameters,omitzero"`
		Nodes         []jsontext.Value `json:"nodes"`
		XUI           jsontext.Value   `json:"x-ui,omitzero"`
	}

	if err := json.Unmarshal(
		raw,
		&draft,
		json.RejectUnknownMembers(true),
	); err != nil {
		return nil, nil, NewValidationResult([]FieldError{decodeError(err)})
	}

	if issue := checkEnvelope(draft.SchemaVersion, draft.XUI); issue != nil {
		return nil, nil, NewValidationResult([]FieldError{*issue})
	}

	indexes, issues := branchIndexes(draft.Nodes, target)
	if len(issues) > 0 {
		return nil, nil, NewValidationResult(issues)
	}

	for i, index := range indexes {
		draft.Nodes[i] = draft.Nodes[index]
	}

	draft.Nodes = draft.Nodes[:len(indexes)]
	draft.Settings = Settings{}
	draft.XUI = nil
	draft.Title = cmp.Or(draft.Title, "Предпросмотр")
	draft.Evaluation = "true"

	projected, err := json.Marshal(draft)
	if err != nil {
		return nil, nil, NewValidationResult([]FieldError{decodeError(err)})
	}

	return projected, indexes, NewValidationResult(nil)
}

func branchIndexes(
	nodes []jsontext.Value,
	target string,
) ([]int, []FieldError) {
	byID := make(map[string]int, len(nodes))
	for i, raw := range nodes {
		var node struct {
			ID string `json:"id"`
		}

		err := json.Unmarshal(raw, &node)
		if err != nil || !branchNodeID.MatchString(node.ID) {
			return nil, addIssue(
				nil,
				nodePath(i).AppendToken("id"),
				"invalid_node_id",
				"Укажите корректный ID узла.",
			)
		}

		if _, exists := byID[node.ID]; exists {
			return nil, addIssue(
				nil,
				nodePath(i).AppendToken("id"),
				"duplicate_node_id",
				"ID узла уже используется.",
			)
		}

		byID[node.ID] = i
	}

	start, exists := byID[target]
	if !exists {
		return nil, addIssue(
			nil,
			"/node_id",
			"unknown_node",
			"Узел не найден в графе.",
		)
	}

	selected := make([]bool, len(nodes))

	selected[start] = true

	queue := []int{start}

	for head := 0; head < len(queue); head++ {
		index := queue[head]

		var node struct {
			Inputs []string `json:"inputs"`
		}

		if err := json.Unmarshal(nodes[index], &node); err != nil {
			issue := decodeError(err)

			issue.Path = string(nodePath(index)) + issue.Path

			return nil, []FieldError{issue}
		}

		for _, input := range node.Inputs {
			// Отсутствующие входы проверяет validateGraph вместе с остальными связями.
			if i, ok := byID[input]; ok && !selected[i] {
				selected[i] = true
				queue = append(queue, i)
			}
		}
	}

	indexes := queue[:0]
	for i, include := range selected {
		if include {
			indexes = append(indexes, i)
		}
	}

	return indexes, nil
}

// ValidateBranch проверяет проекцию [PreviewBranch] без требования выхода и внешних источников вариантов.
func ValidateBranch(raw []byte) (Report, ValidationResult) {
	return Validate(raw, ValidationContext{branch: true})
}
