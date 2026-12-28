package pipeline_test

import (
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.10.3 № 037.
func TestApproxQuantileTickets(t *testing.T) {
	t.Parallel()

	const props = `{"table":"tickets","column":"seconds","quantile":0.5,"output_column":"estimated_median","group_by":["queue"]}`

	snap := fieldSnapshot("xf.approx.quantile", props)

	snap.DSL.Nodes[0] = sqlNode(
		"src",
		"tickets",
		"SELECT * FROM (VALUES ('B',2),('A',7),('B',4),('B',NULL),('B',3)) t(queue,seconds)",
	)
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	r := runner(t, pipeline.Config{}, nil)
	preview, err := r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)

	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)

	out := run.Nodes["fields"].Tables["result"]
	require.Equal(t, out, run.FinalTables["next"])
	require.Equal(t, out.Columns, preview.Tables[1].Columns)
	require.Equal(t, out.Rows, preview.Tables[1].Rows)
	require.Equal(
		t,
		[]table.Column{
			{Name: "queue", Type: table.String},
			{Name: "estimated_median", Type: table.Number},
		},
		out.Columns,
	)
	require.Equal(t, [][]any{{"B", 3.0}, {"A", 7.0}}, out.Rows)
}

func TestApproxQuantileErrors(t *testing.T) {
	t.Parallel()

	r := fieldRunner(
		t,
		&table.Table{
			Columns: []table.Column{
				{Name: "secret", Type: table.String},
				{Name: "n", Type: table.Integer},
			},
		},
	)
	for _, props := range []string{
		`"column":"secret","quantile":0,"output_column":"q"`,
		`"column":"n","quantile":1,"output_column":"SECRET","group_by":["secret"]`,
		`"column":"n","quantile":0.5,"output_column":"q","group_by":["secret","secret"]`,
		`"column":"missing","quantile":0.5,"output_column":"q"`,
		`"column":"n","quantile":95,"output_column":"q"`,
		`"column":"n","output_column":"q"`,
	} {
		snap := fieldSnapshot(
			"xf.approx.quantile",
			`{"table":"orders",`+props+"}",
		)
		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "fields", failure.NodeID)
			require.NotContains(t, err.Error(), "secret")
		}
	}
}
