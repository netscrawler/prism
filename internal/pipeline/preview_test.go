package pipeline_test

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"support_bot/internal/collector"
	"support_bot/internal/dsl"
	"support_bot/internal/export/table"
	"support_bot/internal/params"
	"support_bot/internal/pipeline"

	"github.com/stretchr/testify/require"
)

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
			{"blocks":[{"id":"orders","type":"table","w":12,"table":"orders"}]}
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
	require.NotContains(t, got.HTML, "preview-row-100")
}
