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
		`{"page":{"orientation":"portrait"},"rows":[{"blocks":[` + strings.TrimSuffix(
			first,
			"}",
		) + `,"totals":{"amount":"sum"}}]}]}`,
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
	require.Contains(t, string(got.HTML), ">Итого по 0 строкам выборки")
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

// TestPreviewBlockErrors проверяет изоляцию ошибок макета на готовой выборке (E01, № 133).
func TestPreviewBlockErrors(t *testing.T) {
	t.Parallel()

	snapshot, err := json.Marshal(runqueue.Snapshot{
		PreviewNode: "out",
		Timezone:    "UTC",
		Params:      json.RawMessage(`{"values":{}}`),
		DSL: json.RawMessage(
			`{"schema_version":2,"title":"Orders","uses_period":false,"nodes":[{"id":"out","component":"snk.report","properties":{}}]}`,
		),
	})
	require.NoError(t, err)

	file, err := json.Marshal(
		pipeline.PreviewResult{Tables: []pipeline.TablePreview{
			{
				Name:     "orders",
				Columns:  []table.Column{{Name: "paid", Type: table.Integer}},
				Rows:     [][]any{{int64(12345)}},
				RowCount: 1,
			},
			{
				Name:    "trend",
				Columns: []table.Column{{Name: "day", Type: table.Integer}},
				Rows:    [][]any{{int64(1)}}, RowCount: 1,
			},
		}},
	)
	require.NoError(t, err)

	const (
		good    = `{"id":"good","type":"metric","table":"orders","w":2,"field":"paid"}`
		bad     = `{"id":"bad","type":"metric","table":"orders","w":2,"field":"incorrect"}`
		series  = `{"id":"line","type":"chart","w":2,"kind":"line","table":"orders","x":"paid","series":[{"field":"paid"},{"field":""}]}`
		columns = `{"id":"cols","type":"table","w":2,"table":"orders","columns":[{"field":""}]}`
		scale   = `{"id":"colors","type":"table","w":2,"table":"orders","conditional":[{"scale":{"field":"","stops":["red","green"]}}]}`
	)

	rows := func(blocks ...string) string { return `"rows":[{"blocks":[` + strings.Join(blocks, ",") + `]}]` }
	render := func(content string) (PreviewLayoutResult, error) {
		raw := []byte(`{"page":{"orientation":"portrait"},` + content + `}`)

		return RenderPreviewLayout(
			t.Context(),
			snapshot,
			bytes.NewReader(file),
			"",
			raw,
		)
	}

	mixed := rows(bad, series, columns, scale, good)
	for _, content := range []string{mixed, `"tabs":[{"id":"tab","title":"Orders",` + mixed + `}]`} {
		result, renderErr := render(content)
		require.NoError(t, renderErr)
		require.Contains(t, string(result.HTML), `data-block-id="good"`)
		require.NotContains(t, string(result.HTML), `data-block-id="bad"`)
		require.Len(t, result.Blocks, 5)

		for i, path := range []string{"/field", "/series/1/field", "/columns/0/field", "/conditional/0/scale/field"} {
			b := result.Blocks[i]
			require.Equal(t, "error", b.Status)
			require.NotNil(t, b.Error)
			require.Equal(t, path, b.Error.Path)
			require.NotEmpty(t, b.Error.Message)
			require.NotContains(t, b.Error.Message, "12345")
			require.NotContains(t, b.Error.Message, "incorrect")
		}

		require.Equal(t, "ok", result.Blocks[4].Status)
		require.Nil(t, result.Blocks[4].Error)
	}

	for path, block := range map[string]string{
		"/x":                       `{"id":"c","type":"chart","w":2,"kind":"line","table":"orders","x":"incorrect","series":[{"field":"paid"}]}`,
		"/y":                       `{"id":"c","type":"chart","w":2,"kind":"scatter","table":"orders","x":"paid","y":"incorrect"}`,
		"/split_by":                `{"id":"c","type":"chart","w":2,"kind":"line","table":"orders","x":"paid","value":"paid","split_by":"incorrect"}`,
		"/spark/x":                 `{"id":"m","type":"metric","w":2,"table":"orders","field":"paid","spark":{"table":"trend","x":"incorrect","y":"day"}}`,
		"/spark/y":                 `{"id":"m","type":"metric","w":2,"table":"orders","field":"paid","spark":{"table":"trend","x":"day","y":"incorrect"}}`,
		"/conditional/0/scale/min": `{"id":"t","type":"table","w":2,"table":"orders","conditional":[{"scale":{"field":"paid","min":10,"max":1,"stops":["red","green"]}}]}`,
		"/conditional/0/when":      `{"id":"t","type":"table","w":2,"table":"orders","conditional":[{"target":"row","when":"1 / 0 == 0","bold":true}]}`,
		"/text":                    `{"id":"txt","type":"text","w":2,"text":"${1 / 0}"}`,
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()

			partial, renderErr := render(rows(good, block))
			require.NoError(t, renderErr)
			require.Len(t, partial.Blocks, 2)
			require.Equal(t, "ok", partial.Blocks[0].Status)
			require.NotNil(t, partial.Blocks[1].Error)
			require.Equal(t, path, partial.Blocks[1].Error.Path)
		})
	}

	result, err := render(
		rows(strings.Replace(columns, `"field":""`, `"field":"incorrect"`, 1)),
	)
	require.NoError(t, err)
	require.Len(t, result.Blocks, 1)
	require.NotNil(t, result.Blocks[0].Error)
	require.Equal(t, "/columns/0/field", result.Blocks[0].Error.Path)

	result, err = render(rows(bad))
	require.NoError(t, err)
	require.Len(t, result.Blocks, 1)
	require.Equal(t, "bad", result.Blocks[0].ID)
	require.NotNil(t, result.Blocks[0].Error)

	for _, content := range []string{
		rows(good, good, series),
		rows(strings.Replace(bad, "orders", "missing", 1), series),
		rows(strings.Replace(bad, `"w":2`, `"w":12`, 1), series),
	} {
		_, err = render(content)
		require.Error(t, err)
	}

	var strict layout.Layout

	require.NoError(t, json.Unmarshal([]byte(`{`+rows(bad, good)+`}`), &strict))

	tables, err := pipeline.ReadPreviewTables(bytes.NewReader(file))
	require.NoError(t, err)

	_, err = document.ResolveDashboard(
		t.Context(),
		tables,
		strict,
		document.PageContext{},
	)
	require.ErrorContains(t, err, "/rows/0/blocks/0")
}
