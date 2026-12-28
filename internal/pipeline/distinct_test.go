package pipeline_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.03.2 № 037.
func TestDistinctOrders(t *testing.T) {
	t.Parallel()

	const orders = `SELECT id, client, amount::DECIMAL(8,2) amount FROM (VALUES
 (4,'A',2),(1,'A',9),(3,'A',2),(3,'A',2),(2,NULL,NULL),(5,NULL,1)) t(id,client,amount)`

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, suffix string
		ids             []int64
	}{
		{"", "", []int64{1, 2, 3, 4, 5}},
		{`,"columns":["client"]`, "", []int64{1, 2}},
		{`,"columns":["client"],"order_by":["amount"]`, "", []int64{3, 5}},
		{`,"columns":["client"],"order_by":["amount"]`, " ORDER BY id DESC", []int64{3, 5}},
		{`,"columns":["client","amount"],"order_by":["client"]`, "", []int64{3, 1, 5, 2}},
		{"", " WHERE false", nil},
	} {
		snap := fieldSnapshot("xf.distinct", `{"table":"orders"`+tc.options+"}")

		snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+tc.suffix)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(first(amount)), count(*) FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		require.Equal(
			t,
			result.Nodes["src"].Tables["orders"].Columns,
			out.Columns,
		)
		require.Len(t, out.Rows, len(tc.ids))

		for i, id := range tc.ids {
			require.Equal(t, id, out.Rows[i][0])
		}

		require.Equal(
			t,
			pipeline.TablePreview{
				Name:     "result",
				Columns:  out.Columns,
				Rows:     out.Rows,
				RowCount: len(tc.ids),
			},
			preview.Tables[1],
		)
		require.Equal(
			t,
			[]any{"DECIMAL(8,2)", int64(len(tc.ids))},
			result.FinalTables["next"].Rows[0],
		)
	}
}

func TestDistinctSample(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot("xf.distinct", `{"table":"orders"}`)

	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":3,"columns":[{"name":"id","type":"integer"}],"rows":[[5],[4],[5]]}`,
		),
	}

	r := runner(t, pipeline.Config{}, nil)

	for range 2 {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(
			t,
			[][]any{{int64(4)}, {int64(5)}},
			preview.Tables[1].Rows,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}

func TestDistinctErrors(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.distinct",
		`{"table":"orders","columns":["id"],"order_by":["secret"]}`,
	)
	id := table.Column{Name: "id", Type: table.Integer}

	for _, tc := range []struct {
		col  table.Column
		rows [][]any
		code string
	}{
		{table.Column{Name: "ID", Type: table.Integer}, nil, "duplicate_field"},
		{table.Column{Name: "Secret", Type: table.Integer}, nil, "field_not_found"},
		{table.Column{Name: "secret", Type: "unsupported"}, nil, "distinct_failed"},
		{table.Column{Name: "secret", Type: table.DateTime}, [][]any{{int64(1), time.Unix(0, 1)}}, "distinct_failed"},
	} {
		r := fieldRunner(
			t,
			&table.Table{Columns: []table.Column{id, tc.col}, Rows: tc.rows},
		)
		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, tc.code, failure.Code)
			require.NotContains(t, err.Error(), "secret")
		}
	}
}
