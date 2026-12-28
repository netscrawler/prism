package pipeline_test

import (
	"context"
	"testing"

	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.09.1 № 037.
func TestSampleRows(t *testing.T) {
	t.Parallel()

	const orders = `SELECT id::BIGINT AS id, amount::DECIMAL(18,4) AS __prism_position
    FROM (VALUES (10, 99999999999999.1234), (20, 1), (30, NULL), (40, 4), (50, 5)) t(id,amount)`

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, suffix string
		positions       []int
	}{
		{`"count":2.0,"seed":4.2e1`, "", []int{0, 2}},
		{`"count":2`, "", []int{1, 2}},
		{`"count":2,"seed":0`, "", []int{1, 2}},
		{`"count":0`, "", nil},
		{`"count":2`, " WHERE false", nil},
		{`"count":2147483647,"seed":2147483647`, " UNION ALL SELECT 30, NULL", []int{0, 1, 2, 3, 4, 5}},
	} {
		snap := fieldSnapshot("xf.sample", `{"table":"orders",`+tc.options+"}")

		snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+tc.suffix)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			`SELECT id, typeof(__prism_position), __prism_position::VARCHAR FROM result`,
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
		require.Len(t, out.Rows, len(tc.positions))

		for i, pos := range tc.positions {
			require.Equal(t, input.Rows[pos], out.Rows[i])

			row := run.FinalTables["next"].Rows[i]
			require.Equal(t, out.Rows[i][0], row[0])
			require.Equal(t, "DECIMAL(18,4)", row[1])

			if pos == 0 {
				require.Equal(t, "99999999999999.1234", row[2])
			}
		}
	}
}

func TestSampleSavedInput(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot("xf.sample", `{"table":"orders","count":2,"seed":42}`)

	snap.DSL.Nodes[1].Output = ""
	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":5,"columns":[{"name":"id","type":"integer"}],"rows":[[10],[20],[30],[40],[50]]}`,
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
			[][]any{{int64(10)}, {int64(30)}},
			preview.Tables[1].Rows,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}
