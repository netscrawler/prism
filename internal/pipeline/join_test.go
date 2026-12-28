package pipeline_test

import (
	"slices"
	"testing"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.05 № 037.
func TestJoinOrders(t *testing.T) {
	t.Parallel()

	const (
		orders  = "SELECT * FROM (VALUES (10,1),(11,2),(12,NULL)) t(order_id,customer)"
		regions = "SELECT * FROM (VALUES (1,'A'),(1,'B'),(3,'C'),(NULL,'D')) t(id,region)"
		props   = `{"left_table":"orders","right_table":"regions","keys":[{"left":"customer","right":"id"}]`
	)

	r := runner(t, pipeline.Config{}, nil)
	matched := [][]any{{int64(10), int64(1), "A"}, {int64(10), int64(1), "B"}}
	left := [][]any{{int64(11), int64(2), nil}, {int64(12), nil, nil}}
	right := [][]any{{nil, int64(3), "C"}, {nil, nil, "D"}}

	empty := [][]any{}
	unmatched := slices.Concat([][]any{{int64(10), int64(1), nil}}, left)
	all := [][]any{
		{int64(10), int64(1)},
		{int64(11), int64(2)},
		{int64(12), nil},
	}

	for _, tc := range []struct {
		component, kind      string
		rows, withoutMatches [][]any
	}{
		{"xf.join", "inner", matched, empty},
		{"xf.join", "left", slices.Concat(matched, left), unmatched},
		{"xf.join", "right", slices.Concat(matched, right), empty},
		{"xf.join", "full", slices.Concat(matched, left, right), unmatched},
		{"xf.lookup", "", slices.Concat(matched, left), unmatched},
		{"xf.semi", "", all[:1], empty},
		{"xf.anti", "", all[1:], all},
	} {
		options := props
		if tc.kind != "" {
			options += `,"join_type":"` + tc.kind + `"`
		}

		columns := []table.Column{
			{Name: "order_id", Type: table.Integer},
			{Name: "customer", Type: table.Integer},
		}
		if tc.component != "xf.semi" && tc.component != "xf.anti" {
			columns = append(
				columns,
				table.Column{Name: "region", Type: table.String},
			)
		}

		for query, want := range map[string][][]any{regions: tc.rows, regions + " WHERE false": tc.withoutMatches} {
			snap := fieldSnapshot(tc.component, options+"}")
			nodes := snap.DSL.Nodes

			nodes[0] = sqlNode("src", "orders", orders)
			nodes[1].Inputs = []string{"regions", "src"}
			snap.DSL.Nodes = slices.Insert(
				nodes,
				1,
				sqlNode("regions", "", query),
			)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			for range 2 {
				preview, err := r.Preview(t.Context(), snap, "fields")
				require.NoError(t, err)
				require.Len(t, preview.Tables, 3)
				require.Equal(
					t,
					pipeline.TablePreview{
						Name:     "result",
						Columns:  columns,
						Rows:     want,
						RowCount: len(want),
					},
					preview.Tables[2],
				)
			}

			slices.Reverse(snap.DSL.Nodes[2].Inputs)

			result, err := r.Run(t.Context(), snap)
			require.NoError(t, err)

			out := result.Nodes["fields"].Tables["result"]
			require.Equal(t, want, out.Rows)
			require.Equal(t, columns, out.Columns)
			require.Equal(t, out, result.FinalTables["next"])
		}
	}
}

func TestJoinErrors(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	for _, query := range []string{"SELECT 1 AS missing", "SELECT 'secret' AS id WHERE false", "SELECT 1 AS id, 'secret' AS NOTE"} {
		snap := fieldSnapshot(
			"xf.lookup",
			`{"left_table":"orders","right_table":"regions","keys":[{"left":"customer","right":"id"}]}`,
		)

		snap.DSL.Nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT 1 AS customer, 'secret' AS note",
		)
		snap.DSL.Nodes[1].Inputs = []string{"src", "regions"}
		snap.DSL.Nodes = slices.Insert(
			snap.DSL.Nodes,
			1,
			sqlNode("regions", "", query),
		)

		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "join_failed", failure.Code)
			require.NotContains(t, err.Error(), "secret")
		}
	}
}

func TestTablesRequireDifferentProducers(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.semi",
		`{"left_table":"a","right_table":"b","keys":[{"left":"value","right":"value"}]}`,
	)

	snap.DSL.Nodes[1].Inputs = []string{"one", "two"}
	snap.DSL.Nodes = slices.Insert(
		snap.DSL.Nodes,
		1,
		dsl.Node{
			ID:        "one",
			Component: "xf.lua",
			Inputs:    []string{"src"},
			Properties: []byte(
				`{"script":"return {a=inputs.orders,b=inputs.orders}"}`,
			),
		},
		dsl.Node{
			ID:         "two",
			Component:  "xf.lua",
			Inputs:     []string{"src"},
			Properties: []byte(`{"script":"return {c=inputs.orders}"}`),
		},
	)

	_, err := checkRunner(t).Run(t.Context(), snap)

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "invalid_join_inputs", failure.Code)

	snap.DSL.Nodes[3].Component = "xf.join.cross"
	snap.DSL.Nodes[3].Properties = []byte(
		`{"left_table":"a","right_table":"b"}`,
	)
	_, err = checkRunner(t).Run(t.Context(), snap)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "invalid_join_inputs", failure.Code)

	snap.DSL.Nodes[3].Component = "xf.union"
	snap.DSL.Nodes[3].Properties = []byte(`{"tables":["a","b"]}`)
	_, err = checkRunner(t).Run(t.Context(), snap)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "invalid_set_inputs", failure.Code)

	snap.DSL.Nodes[3].Component = "xf.map"
	snap.DSL.Nodes[3].Properties = []byte(
		`{"main_table":"a","lookups":[{"table":"b","keys":[{"left":"value","right":"value"}]}],"fields":[{"table":"a","field":"value","name":"value"}]}`,
	)
	_, err = checkRunner(t).Run(t.Context(), snap)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "invalid_map_inputs", failure.Code)
}

// @D11.11 № 037.
func TestCrossJoin(t *testing.T) {
	t.Parallel()

	const (
		codes  = "SELECT * FROM (VALUES (2),(1)) t(code)"
		labels = "SELECT * FROM (VALUES ('а'),(NULL),('а')) t(label)"
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		left, right string
		count       int
		code        string
	}{
		{codes, labels, 6, ""},
		{codes + " WHERE false", labels, 0, ""},
		{codes, labels + " WHERE false", 0, ""},
		{"SELECT i AS code FROM range(100) t(i)", "SELECT i::VARCHAR AS label FROM range(1000) t(i)", 100_000, ""},
		{"SELECT i AS code FROM range(101) t(i)", "SELECT i FROM range(1000) t(i)", 0, "cross_join_limit"},
		{codes, "SELECT 'secret' AS CODE WHERE false", 0, "join_failed"},
	} {
		snap := fieldSnapshot(
			"xf.join.cross",
			`{"left_table":"orders","right_table":"labels"}`,
		)
		nodes := snap.DSL.Nodes

		nodes[0] = sqlNode("src", "orders", tc.left)
		nodes[1].Inputs = []string{"labels", "src"}
		snap.DSL.Nodes = slices.Insert(
			nodes,
			1,
			sqlNode("labels", "", tc.right),
		)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		preview, pe := r.Preview(t.Context(), snap, "fields")
		slices.Reverse(snap.DSL.Nodes[2].Inputs)

		result, re := r.Run(t.Context(), snap)
		if tc.code != "" {
			for _, err := range []error{pe, re} {
				var failure *pipeline.NodeError

				require.ErrorAs(t, err, &failure)
				require.Equal(t, tc.code, failure.Code)
				require.NotContains(t, failure.Message, "secret")
			}

			if tc.code == "cross_join_limit" {
				const message = "Число пар (101 × 1000) превышает 100 000 строк. Сократите входные таблицы."

				require.Equal(t, message, preview.Telemetry[2].Message)
				require.Equal(t, message, result.Telemetry[2].Message)
			}

			continue
		}

		require.NoError(t, pe)
		require.NoError(t, re)

		out := result.Nodes["fields"].Tables["result"]
		require.Len(t, out.Rows, tc.count)
		require.Equal(
			t,
			[]table.Column{
				{Name: "code", Type: table.Integer},
				{Name: "label", Type: table.String},
			},
			out.Columns,
		)
		require.Equal(t, out, result.FinalTables["next"])
		require.Len(t, preview.Tables, 3)

		sample := preview.Tables[2]
		require.Equal(t, tc.count, sample.RowCount)
		require.Equal(t, out.Columns, sample.Columns)

		if tc.count == 6 {
			require.Equal(t, [][]any{
				{int64(2), "а"},
				{int64(2), nil},
				{int64(2), "а"},
				{int64(1), "а"},
				{int64(1), nil},
				{int64(1), "а"},
			}, out.Rows)
			require.Equal(t, out.Rows, sample.Rows)
		}
	}
}
