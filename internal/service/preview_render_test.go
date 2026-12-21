package service

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"prism/internal/export"
	"prism/internal/export/document"
	"prism/internal/export/layout"
	"prism/internal/export/render/html"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/runqueue"

	"github.com/stretchr/testify/require"
)

// TestRenderPreviewLayout сравнивает каждую правку с HTML-экспортом исходных типизированных данных.
func TestRenderPreviewLayout(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	run := time.Date(2026, 12, 20, 20, 10, 0, 0, time.UTC)
	sample := pipeline.TablePreview{
		Name: "sales", Columns: []table.Column{
			{Name: "region", Type: table.String},
			{Name: "amount", Type: table.Number},
			{Name: "exact", Type: table.Integer},
			{Name: "elapsed", Type: table.Duration},
			{Name: "day", Type: table.Date},
			{Name: "end", Type: table.DateTime},
			{Name: "active", Type: table.Boolean},
			{Name: "label", Type: table.String},
		},
		Rows: [][]any{
			{
				"Центр",
				12.5,
				int64(9007199254740993),
				time.Hour,
				run,
				run,
				true,
				nil,
			},
			{"Север", 30.0, int64(7), time.Minute, run, run, false, ""},
		}, RowCount: 2,
	}
	snapshot, err := json.Marshal(runqueue.Snapshot{
		PreviewNode: "out",
		RunTime:     run,
		Timezone:    "UTC",
		Params:      json.RawMessage(`{"values":{}}`),
		DSL: json.RawMessage(
			`{"schema_version":2,"title":"Продажи по регионам","uses_period":false,"nodes":[{"id":"out","component":"snk.report","properties":{}}]}`,
		),
	})
	require.NoError(t, err)

	file, err := json.Marshal(
		pipeline.PreviewResult{Tables: []pipeline.TablePreview{sample}},
	)
	require.NoError(t, err)

	tables, err := pipeline.ReadPreviewTables(bytes.NewReader(file))
	require.NoError(t, err)
	require.Equal(t, sample.Rows, tables["sales"].Rows)

	const (
		first = `{"id":"data","type":"table","w":12,"table":"sales","title":"Регионы"}`
		chart = `{"id":"trend","type":"chart","w":6,"kind":"line","table":"sales","x":"region","series":[{"field":"amount"}]}`
	)

	renamed := strings.Replace(first, "Регионы", "Выручка", 1)
	reordered := strings.TrimSuffix(
		renamed,
		"}",
	) + `,"columns":[{"field":"amount"},{"field":"region"}]}`
	narrower := strings.Replace(reordered, `"w":12`, `"w":6`, 1)

	for _, blocks := range []string{first, renamed, reordered, narrower, narrower + "," + chart} {
		rows := `"rows":[{"blocks":[` + blocks + `]}]`
		for _, content := range []string{rows, `"tabs":[{"id":"details","title":"Детали",` + rows + `}]`} {
			raw := []byte(
				`{"page":{"orientation":"portrait","header":"${report.title} ${run.time}"},` + content + `}`,
			)

			var view layout.Layout

			require.NoError(t, json.Unmarshal(raw, &view))

			expected := export.Render(ctx, export.Input{
				Tables: map[string]table.Table{
					"sales": {Columns: sample.Columns, Rows: sample.Rows},
				},
				Layout:  view,
				Formats: []layout.Format{layout.FormatHTML},
				PageContext: document.PageContext{
					Title:    "Продажи по регионам",
					RunTime:  run,
					Location: time.UTC,
				},
			})
			require.Empty(t, expected.Errors)

			got, renderErr := RenderPreviewLayout(
				ctx,
				snapshot,
				bytes.NewReader(file),
				"",
				raw,
			)
			require.NoError(t, renderErr)
			require.True(
				t,
				bytes.Equal(expected.Artifacts[0].Bytes, got.HTML),
				"HTML отличается для %s",
				raw,
			)
			require.Equal(
				t,
				expected.Artifacts[0].HTML.ScriptHashes,
				got.ScriptHashes,
			)

			if strings.Contains(blocks, chart) {
				require.Len(t, html.ChartScriptHashes(got.ScriptHashes), 2)
			}
		}
	}

	empty := sample

	empty.Rows = nil
	empty.RowCount = 0
	file, err = json.Marshal(
		pipeline.PreviewResult{Tables: []pipeline.TablePreview{empty}},
	)
	require.NoError(t, err)

	raw := []byte(
		`{"page":{"orientation":"portrait"},"rows":[{"blocks":[` + first + `]}]}`,
	)
	got, err := RenderPreviewLayout(
		ctx,
		snapshot,
		bytes.NewReader(file),
		"",
		raw,
	)
	require.NoError(t, err)
	require.Contains(t, string(got.HTML), "region")
	require.NotContains(t, string(got.HTML), "Центр")

	source := bytes.Replace(
		snapshot,
		[]byte("snk.report"),
		[]byte("src.postgres"),
		1,
	)

	_, err = RenderPreviewLayout(ctx, source, bytes.NewReader(file), "", raw)
	require.ErrorIs(t, err, models.ErrNotFound)
}
