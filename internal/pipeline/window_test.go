package pipeline_test

import (
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.10.2 @D11.12.1 № 037.
func TestWindowOrders(t *testing.T) {
	t.Parallel()

	const (
		orders = "SELECT * FROM (VALUES ('A',2,30),('B',1,40),('A',1,10),('A',1,20)) t(region,day,amount)"
		common = `{"table":"orders","output_column":"total","group_by":["region"],"order_by":[{"column":"day"}]`
		value  = `,"column":"amount"`
		sum    = value + `,"func":"sum"`
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		component, props string
		want             []any
	}{
		{"xf.aggwin", sum, []any{60, 40, 60, 60}},
		{"xf.cumulative", sum, []any{60, 40, 10, 30}},
		{"xf.rownum", "", []any{3, 1, 1, 2}},
		{"xf.rank", "", []any{3, 1, 1, 1}},
		{"xf.denserank", "", []any{2, 1, 1, 1}},
		{"xf.ntile", `,"buckets":2`, []any{2, 1, 1, 1}},
		{"xf.lead", value + `,"offset":1`, []any{nil, nil, 20, 30}},
		{"xf.lag", value + `,"offset":1`, []any{20, nil, nil, 10}},
		{"xf.first", value, []any{10, 40, 10, 10}},
		{"xf.last", value, []any{30, 40, 30, 30}},
	} {
		for _, suffix := range []string{"", " WHERE false"} {
			snap := fieldSnapshot(tc.component, common+tc.props+"}")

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
				require.EqualValues(t, tc.want[i], out.Rows[i][3], tc.component)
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
	for _, tc := range []struct{ component, props string }{
		{"xf.aggwin", `"func":"sum","column":"secret","output_column":"total"`},
		{"xf.aggwin", `"func":"min","column":"secret","output_column":"SECRET"`},
		{"xf.aggwin", `"func":"count","column":"Secret","output_column":"total"`},
		{"xf.aggwin", `"func":"max","column":"secret","output_column":"total","group_by":["unknown"]`},
		{"xf.aggwin", `"func":"min","column":"secret","output_column":"total","order_by":[{"column":"unknown"}]`},
		{"xf.rank", `"output_column":"SECRET","order_by":[{"column":"secret"}]`},
		{"xf.first", `"column":"unknown","output_column":"x","order_by":[{"column":"secret"}]`},
		{"xf.sessionize", `"time_column":"secret","gap":30,"session_column":"SECRET"`},
	} {
		snap := fieldSnapshot(tc.component, `{"table":"orders",`+tc.props+"}")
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

// @D11.12.2 № 037.
func TestSessionizeEvents(t *testing.T) {
	t.Parallel()

	const (
		props  = `{"table":"orders","time_column":"ts","group_by":["client"],"gap":30}`
		events = `SELECT * FROM (VALUES
		('A','2026-01-01 11:00:01'), ('B','2026-01-01 10:30:00'),
		('A','2026-01-01 10:00:00'), ('A','2026-01-01 10:00:00'),
		('A','2026-01-01 10:30:00')) t(client,ts)`
	)

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.sessionize", props)

	snap.DSL.Nodes[0] = sqlNode("src", "orders", events)
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	preview, err := r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)

	run, err := r.Run(t.Context(), snap)
	require.NoError(t, err)

	out := run.Nodes["fields"].Tables["result"]
	require.Equal(t, out, run.FinalTables["next"])
	require.Equal(t, out.Columns, preview.Tables[1].Columns)
	require.Equal(t, out.Rows, preview.Tables[1].Rows)

	for i, want := range [][2]int64{{2, 1}, {1, 1}, {1, 1}, {1, 2}, {1, 3}} {
		require.Equal(t, []any{want[0], want[1]}, out.Rows[i][2:])
	}
}
