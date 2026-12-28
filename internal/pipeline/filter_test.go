package pipeline_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.03.1 № 037.
func TestFilterOrders(t *testing.T) {
	t.Parallel()

	const (
		props  = `{"table":"orders","conditions":[{"column":"status","op":"eq","values":["paid"]},{"column":"amount","op":"ge","values":["10.00"]}]`
		orders = `SELECT id, status, amount::DECIMAL(8,2) amount FROM (VALUES
 (1,'paid',10.00),(2,'paid',9.99),(3,NULL,12.00),(4,'paid',13.00)) t(id,status,amount)`
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		options, where string
		ids            []int64
	}{
		{"", "", []int64{1, 4}},
		{`,"mode":"reject"`, "", []int64{2, 3}},
		{`,"match":"any"`, "", []int64{1, 2, 3, 4}},
		{`,"match":"any","mode":"reject"`, "", nil},
		{"", " WHERE false", nil},
		{`,"mode":"reject"`, " WHERE false", nil},
	} {
		snap := fieldSnapshot("xf.filter", props+tc.options+"}")

		snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+tc.where)
		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof(first(amount)) FROM result",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		src := result.Nodes["src"].Tables["orders"]
		require.Equal(t, src.Columns, out.Columns)
		require.Len(t, out.Rows, len(tc.ids))

		for i, id := range tc.ids {
			require.Equal(t, src.Rows[id-1], out.Rows[i])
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
		require.Equal(t, "DECIMAL(8,2)", result.FinalTables["next"].Rows[0][0])
	}
}

func TestFilterSource(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.filter",
		`{"table":"orders","conditions":[{"column":"id","op":"eq","values":["5"]}]}`,
	)
	row := []any{int64(5), time.Unix(0, 1)}
	input := &table.Table{
		Columns: []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "at", Type: table.DateTime},
		},
		Rows: [][]any{{int64(4), nil}, row, row},
	}
	r := fieldRunner(t, input)
	result, runErr := r.Run(t.Context(), snap)
	require.NoError(t, runErr)
	require.Equal(
		t,
		[][]any{row, row},
		result.Nodes["fields"].Tables["result"].Rows,
	)

	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":2,"columns":[{"name":"id","type":"integer"}],"rows":[[5],[4]]}`,
		),
	}
	for range 2 {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(t, [][]any{{int64(5)}}, preview.Tables[1].Rows)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}

func TestFilterErrors(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.filter",
		`{"table":"orders","mode":"reject","conditions":[{"column":"id","op":"eq","values":["secret"]}]}`,
	)
	for _, tc := range []struct {
		names []string
		code  string
	}{
		{[]string{"ID"}, "field_not_found"},
		{[]string{"id", "ID"}, "duplicate_field"},
		{[]string{"id"}, "filter_failed"},
	} {
		input := &table.Table{}
		for _, name := range tc.names {
			input.Columns = append(
				input.Columns,
				table.Column{Name: name, Type: table.Integer},
			)
		}

		r := fieldRunner(t, input)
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
