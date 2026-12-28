package pipeline_test

import (
	"slices"
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.06 № 037.
func TestSetOperations(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)

	var one, two, three, four any = int64(1), int64(2), int64(3), int64(4)

	for _, tc := range []struct {
		component   string
		full, empty []any
	}{
		{"xf.union", []any{two, one, nil, four, three}, []any{two, one, nil, four, three}},
		{"xf.unionall", []any{two, one, two, nil, four, three, two, nil, nil, two, four}, []any{two, one, two, nil, four, three, two, nil}},
		{"xf.intersect", []any{two, nil}, []any{}},
		{"xf.except", []any{one}, []any{one, four}},
	} {
		const third = "SELECT * FROM (VALUES (NULL),(2),(4)) t(id)"

		for query, values := range map[string][]any{
			third:                               tc.full,
			third + " WHERE false":              tc.empty,
			"SELECT 'secret' AS id WHERE false": nil,
		} {
			snap := fieldSnapshot(tc.component, `{"tables":["a","b","c"]}`)
			nodes := snap.DSL.Nodes

			nodes[0] = sqlNode(
				"a",
				"",
				"SELECT * FROM (VALUES (2),(1),(2),(NULL),(4)) t(id)",
			)
			nodes[1].Inputs = []string{"c", "a", "b"}

			snap.DSL.Nodes = slices.Insert(
				nodes,
				1,
				sqlNode("b", "", "SELECT * FROM (VALUES (3),(2),(NULL)) t(id)"),
				sqlNode("c", "", query),
			)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			if values == nil {
				_, previewErr := r.Preview(t.Context(), snap, "fields")
				_, runErr := r.Run(t.Context(), snap)

				for _, err := range []error{previewErr, runErr} {
					require.ErrorContains(t, err, "set_operation_failed")
					require.NotContains(t, err.Error(), "secret")
				}

				continue
			}

			rows := make([][]any, len(values))
			for i, value := range values {
				rows[i] = []any{value}
			}

			want := pipeline.TablePreview{
				Name:     "result",
				Columns:  []table.Column{{Name: "id", Type: table.Integer}},
				Rows:     rows,
				RowCount: len(rows),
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
			require.Equal(t, rows, out.Rows)
			require.Equal(t, want.Columns, out.Columns)
			require.Equal(t, out, result.FinalTables["next"])
		}
	}
}
