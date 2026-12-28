package pipeline_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.03.3 № 037.
func TestOrderRows(t *testing.T) {
	t.Parallel()

	const (
		orders = `SELECT id, client, amount::DECIMAL(8,2) amount FROM (VALUES
 (4,'A',2),(1,'A',9),(3,'A',2),(2,'A',NULL),(5,'B',1)) t(id,client,amount)`
		keys = `,"order_by":[{"column":"client"},{"column":"amount","direction":"desc"}]`
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		component, options, suffix string
		ids                        []int64
	}{
		{"xf.sort", keys, "", []int64{1, 4, 3, 2, 5}},
		{"xf.topn", keys + `,"count":2.0`, "", []int64{1, 4}},
		{"xf.skip", keys + `,"count":2e0`, "", []int64{3, 2, 5}},
		{"xf.topn", `,"count":2`, "", []int64{4, 1}},
		{"xf.skip", `,"count":2,"order_by":[]`, "", []int64{3, 2, 5}},
		{"xf.topn", keys + `,"count":0`, "", nil},
		{"xf.skip", keys + `,"count":0`, "", []int64{1, 4, 3, 2, 5}},
		{"xf.skip", `,"count":5`, "", nil},
		{"xf.topn", `,"count":2147483647`, "", []int64{4, 1, 3, 2, 5}},
		{"xf.sort", `,"order_by":[{"column":"amount","nulls":"first"}]`, "", []int64{2, 5, 4, 3, 1}},
		{"xf.sort", keys, " WHERE false", nil},
	} {
		snap := fieldSnapshot(tc.component, `{"table":"orders"`+tc.options+"}")

		snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+tc.suffix)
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
		require.Equal(t, out, result.FinalTables["next"])
	}
}

func TestOrderSample(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.topn",
		`{"table":"orders","count":2,"order_by":[{"column":"id"}]}`,
	)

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
}

func TestOrderErrors(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.topn",
		`{"table":"orders","count":0,"order_by":[{"column":"secret"}]}`,
	)
	id := table.Column{Name: "id", Type: table.Integer}

	for _, tc := range []struct {
		col  table.Column
		rows [][]any
		code string
	}{
		{table.Column{Name: "ID", Type: table.Integer}, nil, "duplicate_field"},
		{table.Column{Name: "Secret", Type: table.Integer}, nil, "field_not_found"},
		{table.Column{Name: "secret", Type: table.DateTime}, [][]any{{int64(1), time.Unix(0, 1)}}, "order_failed"},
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

// @D11.09.2 № 037.
func TestRankFilter(t *testing.T) {
	t.Parallel()

	const (
		orders = `SELECT id::BIGINT AS id, region, amount, amount::DECIMAL(18,4) AS __prism_position
 FROM (VALUES (1,'A',70),(2,'B',20),(3,'A',90),(4,'A',70),(5,'B',NULL)) t(id,region,amount)`
		desc    = `"order_by":[{"column":"amount","direction":"desc"}],"count":2e0`
		grouped = `"group_by":["region"],` + desc
	)

	r := runner(t, pipeline.Config{}, nil)
	for _, tc := range []struct {
		options, suffix string
		ids             []int64
	}{
		{grouped, "", []int64{1, 2, 3, 5}},
		{desc, "", []int64{1, 3}},
		{`"group_by":[],` + desc, "", []int64{1, 3}},
		{grouped, " WHERE false", nil},
		{`"group_by":["region"],"order_by":[{"column":"amount","nulls":"first"},{"column":"id","direction":"desc"}],"count":1`, "", []int64{4, 5}},
		{`"group_by":["region","amount"],"order_by":[{"column":"id"}],"count":1`, " UNION ALL SELECT 6,'B',NULL,NULL UNION ALL SELECT 7,'A',NULL,NULL", []int64{1, 2, 3, 5, 7}},
	} {
		snap := fieldSnapshot(
			"xf.rank.filter",
			`{"table":"orders",`+tc.options+"}",
		)

		snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+tc.suffix)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			`SELECT id, typeof(__prism_position) FROM result`,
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
		require.Len(t, out.Rows, len(tc.ids))

		for i, id := range tc.ids {
			require.Equal(t, input.Rows[id-1], out.Rows[i])
			require.Equal(
				t,
				[]any{id, "DECIMAL(18,4)"},
				run.FinalTables["next"].Rows[i],
			)
		}
	}
}

func TestRankFilterSample(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.rank.filter",
		`{"table":"orders","group_by":["region"],"order_by":[{"column":"id"}],"count":1}`,
	)

	snap.DSL.Nodes[1].Output = ""
	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":3,"columns":[{"name":"id","type":"integer"},{"name":"region","type":"string"}],"rows":[[5,null],[4,"A"],[1,null]]}`,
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
			[][]any{{int64(4), "A"}, {int64(1), nil}},
			preview.Tables[1].Rows,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}
