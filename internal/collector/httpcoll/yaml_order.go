package httpcoll

import (
	"fmt"
	"strconv"
	"strings"

	"support_bot/internal/collector"

	"gopkg.in/yaml.v3"
)

const (
	yamlMergeTag = "!!merge"
)

func orderedYAML(
	body []byte,
	root string,
	order *collector.ColumnOrder,
) ([]map[string]any, error) {
	var (
		doc   yaml.Node
		value any
	)

	if err := yaml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode yaml: %w", err)
	}

	if err := doc.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode yaml: %w", err)
	}

	rows, err := docRows(normalizeYAML(value), root, "yaml")
	if err != nil || len(doc.Content) == 0 {
		return rows, err
	}

	node := yamlAlias(doc.Content[0])
	if root != "" {
		for key := range strings.SplitSeq(root, ".") {
			node = yamlKey(node, key)
		}
	}

	if node == nil {
		return rows, nil
	}

	items := []*yaml.Node{node}
	if node.Kind == yaml.SequenceNode {
		items = node.Content
	}

	for i, item := range items {
		item = yamlAlias(item)
		if item.Kind != yaml.MappingNode {
			order.Add("value")

			continue
		}

		yamlColumns(item, "", rows[i], order)
	}

	return rows, nil
}

func yamlAlias(node *yaml.Node) *yaml.Node {
	for node != nil && node.Kind == yaml.AliasNode {
		node = node.Alias
	}

	return node
}

func yamlKey(node *yaml.Node, name string) *yaml.Node {
	node = yamlAlias(node)
	if node == nil {
		return nil
	}

	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			if yamlKeyName(node.Content[i]) == name &&
				node.Content[i].Tag != yamlMergeTag {
				return yamlAlias(node.Content[i+1])
			}
		}

		for i := 0; i < len(node.Content); i += 2 {
			if node.Content[i].Tag == yamlMergeTag {
				return yamlKey(node.Content[i+1], name)
			}
		}

	case yaml.SequenceNode:
		for _, child := range node.Content {
			if found := yamlKey(child, name); found != nil {
				return found
			}
		}

	default:
	}

	return nil
}

func yamlKeyName(key *yaml.Node) string {
	var value any

	if err := key.Decode(&value); err == nil {
		return fmt.Sprint(value)
	}

	return key.Value
}

func yamlColumns(
	node *yaml.Node,
	prefix string,
	row map[string]any,
	order *collector.ColumnOrder,
) {
	node = yamlAlias(node)

	if _, exists := row[prefix]; prefix != "" && exists {
		order.Add(prefix)
	}

	switch node.Kind {
	case yaml.MappingNode:
		for i := 0; i < len(node.Content); i += 2 {
			key, value := node.Content[i], node.Content[i+1]
			if key.Tag == yamlMergeTag {
				yamlMergeColumns(value, prefix, row, order)

				continue
			}

			name := yamlKeyName(key)
			if prefix != "" {
				name = prefix + "." + name
			}

			yamlColumns(value, name, row, order)
		}

	case yaml.SequenceNode:
		if prefix == "" {
			return
		}

		for i, child := range node.Content {
			yamlColumns(child, prefix+"."+strconv.Itoa(i), row, order)
		}

	default:
	}
}

func yamlMergeColumns(
	node *yaml.Node,
	prefix string,
	row map[string]any,
	order *collector.ColumnOrder,
) {
	node = yamlAlias(node)
	if node.Kind == yaml.SequenceNode {
		for _, child := range node.Content {
			yamlColumns(child, prefix, row, order)
		}

		return
	}

	yamlColumns(node, prefix, row, order)
}
