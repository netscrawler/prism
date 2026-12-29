package pipeline

import (
	"context"
	"maps"
	"slices"

	"prism/internal/export/render/html"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/params"
)

const (
	previewRowLimit   = 100
	sourceSampleLimit = 500
)

// PreviewResult содержит образцы таблиц узла и HTML для выхода отчёта.
type PreviewResult struct {
	Sampled      bool                      `json:"sampled,omitempty"`
	Source       *TablePreview             `json:"-"`
	Telemetry    []models.RunNodeTelemetry `json:"-"`
	Tables       []TablePreview            `json:"tables"`
	HTML         string                    `json:"html,omitempty"`
	ScriptHashes []string                  `json:"script_hashes,omitempty"`
}

// TablePreview содержит схему, полное число строк и первые строки таблицы.
type TablePreview struct {
	InputNodeID string         `json:"input_node_id,omitempty"`
	Name        string         `json:"name"`
	Columns     []table.Column `json:"columns"`
	RowCount    int            `json:"row_count"`
	Rows        [][]any        `json:"rows"`
}

// Preview исполняет выбранный узел и его предков без вычисления условия отчёта.
func (r *Runner) Preview(
	ctx context.Context,
	snap Snapshot,
	nodeID string,
) (PreviewResult, error) {
	run, err := r.run(ctx, snap, &runTarget{nodes: []string{nodeID}})

	var result PreviewResult

	if run != nil {
		result.Telemetry = run.Telemetry
	}

	if err != nil {
		return result, err
	}

	node := run.Nodes[nodeID]

	result.Sampled = snap.SampleInputs != nil
	result.Tables = make([]TablePreview, 0, len(node.Inputs)+len(node.Tables))

	for index, tables := range []map[string]*table.Table{node.Inputs, node.Tables} {
		for _, name := range slices.Sorted(maps.Keys(tables)) {
			if params.IsSQLTableName(name) {
				continue
			}

			data := tables[name]

			preview := TablePreview{
				Name:     name,
				Columns:  data.Columns,
				RowCount: len(data.Rows),
				Rows:     slices.Clone(previewRows(data.Rows, previewRowLimit)),
			}

			if index == 0 {
				preview.InputNodeID = node.inputNodes[name]
			}

			result.Tables = append(result.Tables, preview)

			if snap.SampleSource {
				preview.Rows = previewRows(data.Rows, sourceSampleLimit)

				result.Source = &preview
			}
		}
	}

	if len(run.Artifacts) > 0 {
		file := run.Artifacts[0]

		result.HTML = string(file.Bytes)
		result.ScriptHashes = html.ChartScriptHashes(file.HTML.ScriptHashes)
	}

	return result, nil
}

func previewRows(rows [][]any, limit int) [][]any {
	if rows == nil {
		return [][]any{}
	}

	return rows[:min(len(rows), limit)]
}
