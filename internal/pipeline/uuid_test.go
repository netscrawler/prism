package pipeline_test

import (
	"context"
	"testing"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.08.1 № 037.
func TestUUID(t *testing.T) {
	t.Parallel()

	const (
		props = `{"table":"orders","column":"row\"id"}`
		query = "SELECT * FROM (VALUES (7),(7),(NULL)) t(id)"
		types = `SELECT "row""id", typeof(id), typeof("row""id") FROM result`
		v4    = "^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$"
	)

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.uuid", props)

	snap.DSL.Nodes[0] = sqlNode("src", "orders", query)
	snap.DSL.Nodes[3] = sink("next", "other")
	snap.DSL.Nodes = append(
		snap.DSL.Nodes,
		sqlNode("other", "", types, "fields"),
	)
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	columns := []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: `row"id`, Type: table.String},
	}
	values := []any{int64(7), int64(7), nil}
	seen := map[string]bool{}
	check := func(rows [][]any) {
		t.Helper()
		require.Len(t, rows, len(values))

		for i, row := range rows {
			require.Equal(t, values[i], row[0])

			id, ok := row[1].(string)
			require.True(t, ok)
			require.Regexp(t, v4, id)
			require.False(t, seen[id])

			seen[id] = true
		}
	}

	for range 2 {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.Equal(t, columns, preview.Tables[1].Columns)
		check(preview.Tables[1].Rows)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		require.Equal(t, columns, out.Columns)
		check(out.Rows)
		require.Equal(t, out, result.FinalTables["next"])

		for i, row := range out.Rows {
			require.Equal(
				t,
				[]any{row[1], "INTEGER", "VARCHAR"},
				result.FinalTables["other"].Rows[i],
			)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Run(ctx, snap)
	require.ErrorIs(t, err, context.Canceled)
}

func TestUUIDEmpty(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
	}
	r := fieldRunner(t, input)
	snap := fieldSnapshot("xf.uuid", `{"table":"orders","column":"row_id"}`)
	preview, err := r.Preview(t.Context(), snap, "fields")
	require.NoError(t, err)
	require.Empty(t, preview.Tables[1].Rows)
	require.Equal(t, []table.Column{
		input.Columns[0],
		{Name: "row_id", Type: table.String},
	}, preview.Tables[1].Columns)

	input.Columns[0].Name = "ROW_ID"
	_, err = r.Preview(t.Context(), snap, "fields")
	require.ErrorContains(t, err, "duplicate_field")

	_, err = r.Run(t.Context(), snap)
	require.ErrorContains(t, err, "duplicate_field")
}

func TestUUIDLuaWithoutColumns(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	for script, count := range map[string]int{
		"return {orders={}}":      0,
		"return {orders={{},{}}}": 2,
	} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()

			snap := fieldSnapshot(
				"xf.uuid",
				`{"table":"orders","column":"row_id"}`,
			)

			snap.DSL.Nodes[0] = dsl.Node{
				ID:         "src",
				Component:  "xf.lua",
				Inputs:     []string{"seed"},
				Properties: []byte(`{"script":"` + script + `"}`),
			}
			snap.DSL.Nodes = append(
				snap.DSL.Nodes,
				sqlNode("seed", "", "SELECT 1 AS id"),
			)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			preview, err := r.Preview(t.Context(), snap, "fields")
			require.NoError(t, err)

			result, err := r.Run(t.Context(), snap)
			require.NoError(t, err)

			out := result.FinalTables["next"]
			require.Equal(
				t,
				[]table.Column{{Name: "row_id", Type: table.String}},
				out.Columns,
			)
			require.Equal(t, out.Columns, preview.Tables[1].Columns)
			require.Len(t, out.Rows, count)
			require.Len(t, preview.Tables[1].Rows, count)

			if count == 2 {
				require.NotEqual(t, out.Rows[0], out.Rows[1])
			}
		})
	}
}
