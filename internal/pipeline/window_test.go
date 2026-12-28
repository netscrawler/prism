package pipeline_test

import (
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.10.2 № 037.
func TestWindowOrders(t *testing.T) {
	t.Parallel()

	const (
		orders = "SELECT * FROM (VALUES ('A',2,5),('B',1,7),('A',1,3)) t(region,day,amount)"
		props  = `{"table":"orders","func":"sum","column":"amount","output_column":"total","group_by":["region"],"order_by":[{"column":"day"}]}`
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		component string
		totals    []int64
	}{
		{"xf.aggwin", []int64{8, 7, 8}},
		{"xf.cumulative", []int64{8, 7, 3}},
	} {
		for _, suffix := range []string{"", " WHERE false"} {
			snap := fieldSnapshot(tc.component, props)

			snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+suffix)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			preview, err := r.Preview(t.Context(), snap, "fields")
			require.NoError(t, err)

			run, err := r.Run(t.Context(), snap)
			require.NoError(t, err)

			in := run.Nodes["src"].Tables["orders"]
			out := run.Nodes["fields"].Tables["result"]
			require.Equal(t, out, run.FinalTables["next"])
			require.Equal(t, out.Columns, preview.Tables[1].Columns)
			require.Equal(t, out.Rows, preview.Tables[1].Rows)
			require.Equal(t, in.Columns, out.Columns[:3])
			require.Equal(
				t,
				table.Column{Name: "total", Type: table.Integer},
				out.Columns[3],
			)
			require.Len(t, out.Rows, len(in.Rows))

			for i, row := range in.Rows {
				require.Equal(t, row, out.Rows[i][:3])
				require.Equal(t, tc.totals[i], out.Rows[i][3])
			}
		}
	}
}

func TestWindowErrors(t *testing.T) {
	t.Parallel()

	r := fieldRunner(
		t,
		&table.Table{
			Columns: []table.Column{{Name: "secret", Type: table.String}},
		},
	)
	for _, props := range []string{
		`"func":"sum","column":"secret","output_column":"total"`,
		`"func":"min","column":"secret","output_column":"SECRET"`,
		`"func":"count","column":"Secret","output_column":"total"`,
		`"func":"max","column":"secret","output_column":"total","group_by":["unknown"]`,
		`"func":"min","column":"secret","output_column":"total","order_by":[{"column":"unknown"}]`,
	} {
		snap := fieldSnapshot("xf.aggwin", `{"table":"orders",`+props+"}")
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
