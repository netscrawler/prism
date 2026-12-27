package pipeline_test

import (
	"fmt"
	"testing"

	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestViewEvaluatesAllOutputsAndRendersOnlySelectedHTML(t *testing.T) {
	t.Parallel()

	for _, formats := range []string{`"csv","html"`, `"pdf"`, `"png"`, `"text"`, `"xlsx","csv"`} {
		t.Run(formats, func(t *testing.T) {
			t.Parallel()

			testViewOutput(t, formats)
		})
	}
}

func testViewOutput(t *testing.T, formats string) {
	t.Helper()

	r := runner(t, pipeline.Config{}, nil)
	selected, other := sink("orders"), sink("control")

	selected.Properties = fmt.Appendf(nil,
		`{"title":"Заказы","formats":[%s],"layout":{
		"page":{"orientation":"portrait"},
		"rows":[{"blocks":[{"id":"listing","type":"table","w":12,"table":"orders"}]}]
	}}`, formats,
	)
	other.ID = "other"

	snapshot := pipeline.Snapshot{
		ViewNode: selected.ID,
		DSL: dsl.Report{
			Name:       "orders",
			Evaluation: "report.control[0].value == 7",
			Nodes: []dsl.Node{
				sqlNode(
					"orders",
					"orders",
					`SELECT CASE WHEN idx = 105 THEN 'last-view-row' ELSE 'row' END AS label FROM range(1,106) AS rows(idx) ORDER BY idx`,
				),
				sqlNode("control", "control", "SELECT 7 AS value"),
				sqlNode("unneeded", "", "invalid SQL"),
				{
					ID:         "unneeded_check",
					Component:  "qa.assert",
					Inputs:     []string{"unneeded"},
					Properties: []byte(`{"sql":"SELECT false AS ok"}`),
				},
				selected,
				other,
			},
		},
	}

	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.False(t, result.Skipped)
	require.Equal(t, pipeline.Succeeded, result.Nodes["control"].Status)
	require.Equal(t, pipeline.Pruned, result.Nodes["unneeded_check"].Status)
	require.Equal(t, pipeline.Pruned, result.Nodes["unneeded"].Status)
	require.Equal(t, pipeline.Skipped, result.Nodes[other.ID].Status)
	require.Len(t, result.Artifacts, 1)
	require.Equal(t, layout.FormatHTML, result.Artifacts[0].Format)
	require.Equal(t, selected.ID, result.Artifacts[0].NodeID)
	require.Contains(t, string(result.Artifacts[0].Bytes), "last-view-row")
	require.Nil(t, result.Dashboard)

	snapshot.DSL.Evaluation = "report.control[0].value == 0"
	result, err = r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.True(t, result.Skipped)
	require.Empty(t, result.Artifacts)
}
