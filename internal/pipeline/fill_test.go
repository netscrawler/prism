package pipeline_test

import (
	"context"
	"testing"

	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.09.3 № 037.
func TestFill(t *testing.T) {
	t.Parallel()

	const (
		series = `SELECT * FROM (VALUES ('A',2,NULL),('B',1,NULL),('A',1,7),('A',3,9),('B',2,4)) s(sensor,t,v)`
		keys   = `"group_by":["sensor"],"order_by":[{"column":"t"}]`
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		component, props, suffix string
		want                     []any
	}{
		{"xf.fill_forward", keys, "", []any{int64(7), nil, int64(7), int64(9), int64(4)}},
		{"xf.fill_backward", keys, "", []any{int64(9), int64(4), int64(7), int64(9), int64(4)}},
		{"xf.fill_constant", `"value":"0"`, "", []any{int64(0), int64(0), int64(7), int64(9), int64(4)}},
		{"xf.fill_forward", `"order_by":[{"column":"t","direction":"desc"}]`, "", []any{int64(9), int64(4), int64(7), int64(9), int64(4)}},
		{"xf.fill_backward", keys, " WHERE false", nil},
	} {
		snap := fieldSnapshot(
			tc.component,
			`{"table":"orders","column":"v",`+tc.props+"}",
		)

		snap.DSL.Nodes[0] = sqlNode("src", "orders", series+tc.suffix)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			`SELECT *,typeof(v) FROM result`,
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		run, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		input := run.Nodes["src"].Tables["orders"]
		out := run.Nodes["fields"].Tables["result"]
		require.Equal(t, input.Columns, out.Columns)
		require.Equal(t, out.Columns, preview.Tables[1].Columns)
		require.Equal(t, out.Rows, preview.Tables[1].Rows)
		require.Len(t, out.Rows, len(tc.want))

		for i, v := range tc.want {
			if i < 2 {
				require.Nil(t, input.Rows[i][2])
			}

			require.Equal(t, input.Rows[i][:2], out.Rows[i][:2])
			require.Equal(t, v, out.Rows[i][2])
			require.Equal(
				t,
				[]any{input.Rows[i][0], input.Rows[i][1], v, "INTEGER"},
				run.FinalTables["next"].Rows[i],
			)
		}
	}
}

func TestFillSample(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.fill_forward",
		`{"table":"orders","column":"v","group_by":["sensor","area"],"order_by":[{"column":"t"},{"column":"area"}]}`,
	)

	snap.DSL.Nodes[1].Output = ""
	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":4,"columns":[{"name":"sensor","type":"string"},{"name":"area","type":"string"},{"name":"t","type":"integer"},{"name":"v","type":"string"}],"rows":[[null,"A",null,null],[null,"A",1,""],[null,"B",1,null],[null,"A",1,null]]}`,
		),
	}

	r := runner(t, pipeline.Config{}, nil)

	for range 2 {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(t, "fields", preview.Tables[1].Name)
		require.Equal(
			t,
			[][]any{
				{nil, "A", nil, ""},
				{nil, "A", int64(1), ""},
				{nil, "B", int64(1), nil},
				{nil, "A", int64(1), ""},
			},
			preview.Tables[1].Rows,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}
