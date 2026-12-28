package pipeline_test

import (
	"slices"
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.07 № 037.
func TestMapOrders(t *testing.T) {
	t.Parallel()

	const tags = "SELECT * FROM (VALUES (1,'X'),(1,'Y'),(1,'Z')) t(id,name)"

	r := runner(t, pipeline.Config{}, nil)
	one := int64(1)
	matched := [][]any{
		{one, "A", "X"},
		{one, "A", "Y"},
		{one, "A", "Z"},
		{one, "B", "X"},
		{one, "B", "Y"},
		{one, "B", "Z"},
	}
	missing := [][]any{{one, "A", nil}, {one, "B", nil}}
	extra := [][]any{{int64(2), nil, nil}, {nil, nil, nil}}

	for _, tc := range []struct {
		kind, query string
		rows        [][]any
	}{
		{"left", tags, slices.Concat(matched, extra)},
		{"inner", tags, matched},
		{"left", tags + " WHERE false", slices.Concat(missing, extra)},
		{"inner", tags + " WHERE false", [][]any{}},
		{"left", "SELECT 'secret' id, 'Z' AS name WHERE false", nil},
		{"left", "SELECT 1 id, 'secret' AS missing WHERE false", nil},
	} {
		snap := fieldSnapshot("xf.map", `{"main_table":"orders","lookups":[
  {"table":"cities","keys":[{"left":"id","right":"id"}]},
  {"table":"tags","join_type":"`+tc.kind+`","keys":[{"left":"id","right":"id"}]}],
  "fields":[{"table":"orders","field":"id","name":"order_id"},
  {"table":"cities","field":"name","name":"city"},
  {"table":"tags","field":"name","name":"tag"}]}`)
		nodes := snap.DSL.Nodes

		nodes[0] = sqlNode(
			"src",
			"orders",
			"SELECT * FROM (VALUES (1),(2),(NULL)) t(id)",
		)
		nodes[1].Inputs = []string{"tags", "src", "cities"}
		nodes[3] = sink("next", "other")
		nodes = append(
			nodes,
			sqlNode("other", "", "SELECT count(*) FROM result", "fields"),
		)
		snap.DSL.Nodes = slices.Insert(
			nodes,
			1,
			sqlNode(
				"cities",
				"",
				"SELECT * FROM (VALUES (1,'A'),(1,'B'),(NULL,'C')) t(id,name)",
			),
			sqlNode("tags", "", tc.query),
		)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		if tc.rows == nil {
			_, pe := r.Preview(t.Context(), snap, "fields")
			_, re := r.Run(t.Context(), snap)

			for _, err := range []error{pe, re} {
				require.ErrorContains(t, err, "map_failed")
				require.NotContains(t, err.Error(), "secret")
			}

			continue
		}

		want := pipeline.TablePreview{
			Name: "result",
			Columns: []table.Column{
				{Name: "order_id", Type: table.Integer},
				{Name: "city", Type: table.String},
				{Name: "tag", Type: table.String},
			},
			Rows:     tc.rows,
			RowCount: len(tc.rows),
		}
		for range 2 {
			preview, err := r.Preview(t.Context(), snap, "fields")
			require.NoError(t, err)
			require.Equal(t, want, preview.Tables[3])
		}

		slices.Reverse(snap.DSL.Nodes[3].Inputs)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		require.Equal(t, tc.rows, out.Rows)
		require.Equal(t, want.Columns, out.Columns)
		require.Equal(t, out, result.FinalTables["next"])
		require.Equal(
			t,
			[][]any{{int64(len(tc.rows))}},
			result.FinalTables["other"].Rows,
		)
	}
}
