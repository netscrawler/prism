package dataset

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strconv"

	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/google/uuid"
)

var errSelection = errors.New(
	"проверьте выделенные узлы, входы, параметры и выходы набора",
)

// FromReport создаёт самостоятельное определение в исходном порядке узлов.
func FromReport(
	report dsl.Report,
	nodes []string,
	outputs []dsl.DatasetOutput,
) (dsl.Dataset, error) {
	selected := make(map[string]bool, len(nodes))
	for _, id := range nodes {
		selected[id] = true
	}

	d := dsl.Dataset{
		SchemaVersion: report.SchemaVersion,
		Parameters:    slices.Clone(report.Parameters),
		Outputs:       outputs,
	}
	for _, node := range report.Nodes {
		if selected[node.ID] {
			d.Nodes = append(d.Nodes, node)
		}
	}

	if len(d.Nodes) != len(nodes) {
		return dsl.Dataset{}, errSelection
	}

	// SQL и Lua могут читать любой параметр. Внешние справочники остаются в отчёте.
	for i, p := range d.Parameters {
		if p.OptionsFrom != nil && !selected[p.OptionsFrom.Node] {
			d.Parameters[i].OptionsFrom = nil
		}
	}

	raw, err := json.Marshal(d)
	if err != nil {
		return dsl.Dataset{}, errSelection
	}

	graph, result := dsl.ValidateDataset(raw, dsl.ValidationContext{})
	if !result.Valid || !matchingColumns(graph) {
		return dsl.Dataset{}, errSelection
	}

	return graph, nil
}

func matchingColumns(d dsl.Dataset) bool {
	type output struct{ node, table string }

	columns := make(map[output][]table.Column)

	for _, out := range d.Outputs {
		columns[output{out.Node, out.Table}] = out.Columns
	}

	for _, node := range d.Nodes {
		tables := node.OutputTables()
		for _, declared := range tables {
			key := output{node.ID, declared.Table}
			if len(declared.Columns) > 0 {
				if len(columns[key]) > 0 &&
					!slices.Equal(columns[key], declared.Columns) {
					return false
				}

				columns[key] = declared.Columns
			}

			if len(tables) == 1 {
				columns[output{node.ID, ""}] = columns[key]
			}
		}
	}

	for _, p := range d.Parameters {
		src := p.OptionsFrom
		if src == nil {
			continue
		}

		cols := columns[output{src.Node, src.Table}]
		if len(cols) > 0 &&
			!slices.ContainsFunc(
				cols,
				func(col table.Column) bool { return col.Name == src.Field },
			) {
			return false
		}
	}

	return true
}

// При запросе вариантов сам параметр не передаётся, а набор потребует его до запуска.
func needsMissingParameter(
	report dsl.Report,
	selected map[string][]dsl.DatasetOutput,
) bool {
	var queue []string

	for _, p := range report.Parameters {
		if p.Required && p.Default == nil && p.OptionsFrom != nil {
			queue = append(queue, p.OptionsFrom.Node)
		}
	}

	if len(queue) == 0 {
		return false
	}

	inputs := make(map[string][]string, len(report.Nodes))
	for _, n := range report.Nodes {
		inputs[n.ID] = n.Inputs
	}

	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if _, ok := selected[id]; ok {
			return true
		}

		queue = append(queue, inputs[id]...)
		delete(inputs, id)
	}

	return false
}

func comparableGraph(d dsl.Dataset) (jsontext.Value, error) {
	raw, err := json.Marshal(
		dsl.Dataset{Nodes: d.Nodes, Parameters: d.Parameters},
	)
	if err != nil {
		return nil, err
	}

	v := jsontext.Value(raw)

	err = v.Canonicalize(
		jsontext.CanonicalizeRawInts(false),
		jsontext.CanonicalizeRawFloats(false),
	)

	return v, err
}

// Extract заменяет выделение источниками опубликованных таблиц без изменения оригинала.
func Extract(
	report dsl.Report,
	nodes []string,
	id uuid.UUID,
	published dsl.Dataset,
) (dsl.Report, error) {
	selected, err := FromReport(report, nodes, published.Outputs)
	if err != nil {
		return dsl.Report{}, err
	}

	want, err := comparableGraph(selected)
	if err != nil {
		return dsl.Report{}, errSelection
	}

	got, err := comparableGraph(published)
	if err != nil || !bytes.Equal(want, got) || id == uuid.Nil {
		return dsl.Report{}, errSelection
	}

	return replaceSelection(report, id, selected)
}

func replaceSelection(
	report dsl.Report,
	id uuid.UUID,
	d dsl.Dataset,
) (dsl.Report, error) {
	tables := make(map[string][]dsl.DatasetOutput, len(d.Nodes))
	for _, node := range d.Nodes {
		tables[node.ID] = node.OutputTables()
	}

	if needsMissingParameter(report, tables) {
		return dsl.Report{}, errSelection
	}

	used := make(map[string]bool)
	for _, node := range report.Nodes {
		if _, selected := tables[node.ID]; selected {
			continue
		}

		for _, input := range node.Inputs {
			used[input] = true
		}
	}

	refs := make(map[string]string)
	for _, p := range report.Parameters {
		refs[p.Name] = p.Name
	}

	outputs := make(map[string]string)
	for _, out := range d.Outputs {
		outputs[out.Table] = out.Node
	}

	result := report

	result.Parameters = slices.Clone(report.Parameters)
	result.Nodes = nil

	nextID := sourceIDs(report)
	replacements := make(map[string][]string)

	for _, node := range report.Nodes {
		declared, selected := tables[node.ID]
		if !selected {
			result.Nodes = append(result.Nodes, node)

			continue
		}

		for _, out := range declared {
			name := out.Table
			sourceID := node.ID

			if len(replacements[node.ID]) > 0 {
				sourceID = nextID()
			}

			option := redirectOptions(result, node.ID, name, sourceID)
			if !used[node.ID] && !option {
				continue
			}

			if outputs[name] != node.ID {
				return dsl.Report{}, errSelection
			}

			props, err := json.Marshal(
				Source{ID: id, Table: name, References: refs},
			)
			if err != nil {
				return dsl.Report{}, err
			}

			result.Nodes = append(result.Nodes, dsl.Node{
				ID:         sourceID,
				Component:  dsl.DatasetSource,
				Output:     name,
				Properties: props,
			})
			replacements[node.ID] = append(replacements[node.ID], sourceID)
		}
	}

	if len(replacements) == 0 {
		return dsl.Report{}, errSelection
	}

	for i, node := range result.Nodes {
		var inputs []string

		for _, input := range node.Inputs {
			if _, selected := tables[input]; !selected {
				inputs = append(inputs, input)

				continue
			}

			if len(replacements[input]) == 0 {
				return dsl.Report{}, errSelection
			}

			inputs = append(inputs, replacements[input]...)
		}

		result.Nodes[i].Inputs = inputs
	}

	return result, nil
}

func redirectOptions(report dsl.Report, node, name, id string) bool {
	used := false
	for i, p := range report.Parameters {
		src := p.OptionsFrom
		if src != nil && src.Node == node &&
			(src.Table == "" || src.Table == name) {
			option := *src

			option.Node = id
			report.Parameters[i].OptionsFrom = &option
			used = true
		}
	}

	return used
}

func sourceIDs(report dsl.Report) func() string {
	taken := make(map[string]bool)
	for _, node := range report.Nodes {
		taken[node.ID] = true
	}

	n := 0

	return func() string {
		for {
			n++

			id := "dataset_" + strconv.Itoa(n)

			if !taken[id] {
				return id
			}
		}
	}
}
