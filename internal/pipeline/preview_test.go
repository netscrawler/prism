package pipeline_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math"
	"sync/atomic"
	"testing"

	static "prism/assets"
	"prism/internal/collector"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/params"
	"prism/internal/pipeline"
	"prism/internal/pkg/secret"

	"github.com/stretchr/testify/require"
)

func TestPreviewMissingColumnInAncestor(t *testing.T) {
	t.Parallel()

	const private = "private_column_secret"

	secret.Register(secret.String(private))

	for _, tc := range []struct{ field, want string }{
		{"nonexistent", "nonexistent"},
		{private, ""},
		{`"private-value"`, ""},
	} {
		snapshot := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			httpSource("stage_data", ""),
			sqlNode(
				"summary",
				"",
				"SELECT "+tc.field+" FROM stage_data",
				"stage_data",
			),
			sqlNode("target", "", "SELECT * FROM summary", "summary"),
		}}}
		got, err := checkRunner(t).Preview(t.Context(), snapshot, "target")
		require.Error(t, err)
		require.Len(t, got.Telemetry, 3)
		require.Equal(t, "sql_failed", got.Telemetry[1].Code)
		require.Equal(t, tc.want, got.Telemetry[1].MissingColumn)
		require.Nil(t, got.Telemetry[2].StartedAt)

		raw, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, `{"tables":null}`, string(raw))
	}
}

func TestPreviewSQLUsesOnlyTargetAndAncestors(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	r := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				calls.Add(1)

				return numbered(7), nil
			},
		),
	})
	snapshot := pipeline.Snapshot{
		DSL: dsl.Report{
			Evaluation: "unknown_evaluation_variable",
			Parameters: []params.Decl{
				{Name: "shown", Type: params.TypeString},
				{Name: "unused", Type: params.TypeString},
			},
			Nodes: []dsl.Node{
				httpSource("source", ""),
				httpSource("other_source", ""),
				sqlNode(
					"ancestor",
					"input",
					"SELECT value + i AS value FROM source, range(130) AS series(i) ORDER BY i",
					"source",
				),
				sqlNode(
					"target",
					"output",
					"SELECT value, shown FROM input, _params ORDER BY value",
					"ancestor",
				),
				sqlNode(
					"descendant",
					"",
					"SELECT * FROM missing_table",
					"target",
				),
				{
					ID:         "check",
					Component:  "qa.assert",
					Inputs:     []string{"other_source"},
					Properties: []byte(`{"sql":"SELECT false AS ok"}`),
				},
				sink("descendant", "other_source"),
			},
		},
		Params: params.Snapshot{Values: params.Values{
			"shown":  "explicit-param-value",
			"unused": "unused-param-value",
		}},
	}

	got, err := r.Preview(t.Context(), snapshot, "target")
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
	require.Empty(t, got.HTML)
	require.Len(t, got.Tables, 2)

	input, output := got.Tables[0], got.Tables[1]
	require.Equal(t, "input", input.Name)
	require.Equal(t, "ancestor", input.InputNodeID)
	require.Empty(t, output.InputNodeID)
	require.Equal(t, "output", output.Name)
	require.Equal(t, 130, input.RowCount)
	require.Equal(t, 130, output.RowCount)
	require.Len(t, input.Rows, 100)
	require.Len(t, output.Rows, 100)
	require.Equal(t, []any{int64(7)}, input.Rows[0])
	require.Equal(t, []any{int64(106), "explicit-param-value"}, output.Rows[99])
	require.Equal(t, []table.Column{
		{Name: "value", Type: table.Integer},
		{Name: "shown", Type: table.String},
	}, output.Columns)

	payload, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "script_hashes")
	require.NotContains(t, string(payload), "_params")
	require.NotContains(t, string(payload), "unused-param-value")
}

func TestPreviewReportRendersHTMLOnSampledRows(t *testing.T) {
	t.Parallel()

	report := sink("orders")

	report.Properties = []byte(`{
		"title":"Предпросмотр",
		"formats":["pdf","html","png","xlsx"],
		"layout":{"page":{"orientation":"portrait"},"rows":[
			{"blocks":[{"id":"orders","type":"table","w":12,"table":"orders","totals":{"item":"count"}}]}
		]}
	}`)

	other := sink("unneeded")

	other.ID = "other_sink"
	other.Properties = []byte(`{"formats":["pdf"]}`)

	snapshot := pipeline.Snapshot{DSL: dsl.Report{
		Evaluation: "false",
		Nodes: []dsl.Node{
			sqlNode(
				"orders",
				"",
				"SELECT 'preview-row-' || i AS item FROM range(101) AS series(i) ORDER BY i",
			),
			report,
			sqlNode("unneeded", "", "SELECT * FROM missing_table"),
			other,
		},
	}}

	got, err := runner(
		t,
		pipeline.Config{},
		nil,
	).Preview(t.Context(), snapshot, "sink")
	require.NoError(t, err)
	require.Len(t, got.Tables, 1)
	require.Equal(t, 101, got.Tables[0].RowCount)
	require.Len(t, got.Tables[0].Rows, 100)
	require.Contains(t, got.HTML, "Предпросмотр")
	require.Contains(t, got.HTML, "preview-row-99")
	require.Contains(t, got.HTML, ">Итого по 100 строкам выборки")
	require.NotContains(t, got.HTML, "preview-row-100")
	require.Empty(t, got.ScriptHashes)
}

func TestPreviewTrustsOnlyChartScripts(t *testing.T) {
	t.Parallel()

	report := sink("orders")

	report.Properties = []byte(`{
		"title":"<script>unexpected()</script>", "formats":["html"],
		"layout":{"page":{"orientation":"portrait"},"rows":[
			{"blocks":[{"id":"trend","type":"chart","w":12,"table":"orders",
				"kind":"line","x":"day","series":[{"field":"amount"}],
				"on_click":{"action":"url","url":"https://example.test/"}}]}
		]}
	}`)

	snapshot := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		sqlNode(
			"orders",
			"",
			"SELECT 'Monday' AS day, 3 AS amount, NULL::VARCHAR AS missing, '' AS blank",
		),
		report,
	}}}

	got, err := runner(
		t,
		pipeline.Config{},
		nil,
	).Preview(t.Context(), snapshot, "sink")
	require.NoError(t, err)
	require.NotContains(t, got.HTML, "<script>unexpected()</script>")

	require.Nil(t, got.Tables[0].Rows[0][2])
	require.Empty(t, got.Tables[0].Rows[0][3])
	require.Len(t, got.ScriptHashes, 2)

	for i, script := range []string{static.ECharts, static.ChartInit} {
		digest := sha256.Sum256([]byte(script))

		require.Equal(
			t,
			"sha256-"+base64.StdEncoding.EncodeToString(digest[:]),
			got.ScriptHashes[i],
		)
	}
}

func TestSourceSample(t *testing.T) {
	t.Parallel()

	for _, count := range []int{0, 1, 500, 501} {
		data := numbered(0)

		data.Rows = make([][]any, count)

		for i := range data.Rows {
			data.Rows[i] = []any{int64(9007199254740993)}
		}

		if count > 1 {
			data.Rows[1][0] = nil
		}

		r := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
			"src.http": fakeSource(
				func(context.Context, collector.SourceRequest) (*table.Table, error) { return data, nil },
			),
		})
		snap := pipeline.Snapshot{
			SampleSource: true,
			DSL: dsl.Report{
				Nodes: []dsl.Node{httpSource("orders", "")},
			},
		}
		got, err := r.Preview(t.Context(), snap, "orders")
		require.NoError(t, err)
		require.NotNil(t, got.Source)
		require.Equal(t, data.Columns, got.Source.Columns)
		require.Equal(t, count, got.Source.RowCount)
		require.Equal(t, data.Rows[:min(count, 500)], got.Source.Rows)
		require.Len(t, got.Tables[0].Rows, min(count, 100))

		raw, err := json.Marshal(got)
		require.NoError(t, err)

		assertVisible := map[string]json.RawMessage{}
		require.NoError(t, json.Unmarshal(raw, &assertVisible))
		require.Len(t, assertVisible, 1)
		require.Contains(t, assertVisible, "tables")
	}
}

// @D08 № 051/2. Только проба ветки заменяет чтение источников выборками.
func TestD08PreviewSampleInputs(t *testing.T) {
	t.Parallel()

	var calls atomic.Int32

	r := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				calls.Add(1)

				return numbered(7), nil
			},
		),
	})
	snap := pipeline.Snapshot{
		DSL: dsl.Report{Nodes: []dsl.Node{
			httpSource("first", "a"),
			httpSource("second", "b"),
			sqlNode(
				"total",
				"",
				"SELECT max(value) AS amount, count(*) AS n FROM a UNION ALL SELECT max(value), count(*) FROM b",
				"first",
				"second",
			),
			sink("total"),
		}},
		SampleInputs: map[string][]byte{},
	}

	for id, name := range map[string]string{"first": "a", "second": "b"} {
		rows := make([][]any, 0)
		if id == "second" {
			for range 500 {
				rows = append(rows, []any{int64(9007199254740993)})
			}

			rows[0][0] = nil
		}

		raw, err := json.Marshal(
			pipeline.TablePreview{
				Name:     name,
				Columns:  numbered(0).Columns,
				Rows:     rows,
				RowCount: len(rows),
			},
		)
		require.NoError(t, err)

		snap.SampleInputs[id] = raw
	}

	got, err := r.Preview(t.Context(), snap, "total")
	require.NoError(t, err)
	require.True(t, got.Sampled)
	require.Len(t, got.Tables, 3)
	require.Equal(t, "first", got.Tables[0].InputNodeID)
	require.Empty(t, got.Tables[0].Rows)
	require.Equal(t, numbered(0).Columns, got.Tables[0].Columns)
	require.Equal(t, "second", got.Tables[1].InputNodeID)
	require.Len(t, got.Tables[1].Rows, 100)
	require.Nil(t, got.Tables[1].Rows[0][0])
	require.Empty(t, got.Tables[2].InputNodeID)
	require.ElementsMatch(
		t,
		[][]any{{nil, int64(0)}, {int64(9007199254740993), int64(500)}},
		got.Tables[2].Rows,
	)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = r.Preview(ctx, snap, "total")
	require.ErrorIs(t, err, context.Canceled)
	delete(snap.SampleInputs, "first")

	_, err = r.Preview(t.Context(), snap, "total")
	require.Error(t, err)
	require.Zero(t, calls.Load())

	_, err = r.Run(t.Context(), snap)
	require.NoError(t, err)
	require.Equal(t, int32(2), calls.Load())
}

// @D11.17.1 № 037.
func TestPreviewNumericRoundNonFinite(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	for _, options := range []string{"", `,"output_column":"rounded"`} {
		snap := fieldSnapshot(
			"xf.num.round",
			`{"table":"orders","column":"v"`+options+`}`,
		)

		snap.DSL.Nodes[0] = sqlNode("src", "orders", `SELECT * FROM (VALUES
			('NaN'::DOUBLE, 'inf'::FLOAT), ('-inf'::DOUBLE, 1), (2.5, 2)) t(v,x)`)
		snap.SampleSource = true
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		_, err = json.Marshal(preview)
		require.NoError(t, err)
		require.Equal(
			t,
			[][]any{{nil, nil}, {nil, 1.0}, {2.5, 2.0}},
			preview.Tables[0].Rows,
		)
		require.True(t, math.IsInf(preview.Source.Rows[0][1].(float64), 1))

		if options == "" {
			require.Equal(
				t,
				[][]any{{nil, nil}, {nil, 1.0}, {3.0, 2.0}},
				preview.Tables[1].Rows,
			)
		} else {
			require.Equal(
				t,
				[][]any{{nil, nil, nil}, {nil, 1.0, nil}, {2.5, 2.0, 3.0}},
				preview.Tables[1].Rows,
			)
			require.True(t, math.IsNaN(preview.Source.Rows[0][0].(float64)))
		}
	}
}
