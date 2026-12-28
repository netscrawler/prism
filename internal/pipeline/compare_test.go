package pipeline_test

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.02.3 № 037.
func TestCompare(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.compare",
		`{"table":"orders","left":"amount","op":"gt","right":"cap","column":"over"}`,
	)

	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		"SELECT typeof(over) FROM result LIMIT 1",
		"fields",
	)
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	input := &table.Table{
		Columns: []table.Column{
			{Name: "amount", Type: table.Integer},
			{Name: "cap", Type: table.Integer},
		},
		Rows: [][]any{
			{int64(9007199254740993), int64(9007199254740992)},
			{int64(1), int64(1)},
			{nil, int64(2)},
			{int64(2), nil},
		},
	}
	r := fieldRunner(t, input)
	want := []any{true, false, nil, nil}

	for _, n := range []int{4, 0} {
		input.Rows = input.Rows[:n]

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		require.Equal(
			t,
			pipeline.TablePreview{
				Name:     "result",
				Columns:  out.Columns,
				Rows:     out.Rows,
				RowCount: n,
			},
			preview.Tables[1],
		)
		require.Equal(
			t,
			table.Column{Name: "over", Type: table.Boolean},
			out.Columns[2],
		)
		require.Equal(t, input.Columns, out.Columns[:2])
		require.Len(t, out.Rows, n)

		for i, row := range out.Rows {
			require.Equal(t, input.Rows[i], row[:2])
			require.Equal(t, want[i], row[2])
			require.Equal(t, "BOOLEAN", result.FinalTables["next"].Rows[0][0])
		}
	}

	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":1,"columns":[{"name":"amount","type":"integer"},{"name":"cap","type":"integer"}],"rows":[[5,4]]}`,
		),
	}
	for range 2 {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(
			t,
			[][]any{{int64(5), int64(4), true}},
			preview.Tables[1].Rows,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}

func TestCompareErrors(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "text", Type: table.String},
		},
		Rows: [][]any{{int64(1), "sensitive"}},
	}
	r := fieldRunner(t, input)

	for _, tc := range []struct{ props, code string }{
		{`"left":"id","right":"id","column":"ID"`, "duplicate_field"},
		{`"left":"ID","right":"id","column":"ok"`, "field_not_found"},
		{`"left":"id","right":"missing","column":"ok"`, "field_not_found"},
		{`"left":"id","right":"text","column":"ok"`, "comparison_failed"},
	} {
		snap := fieldSnapshot("xf.compare", `{"table":"orders",`+tc.props+"}")
		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, tc.code, failure.Code)
			require.NotContains(t, err.Error(), "sensitive")
		}
	}
}

func TestCompareTimePrecision(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.compare",
		`{"table":"orders","left":"a","right":"b","column":"same"}`,
	)
	for _, tc := range []struct {
		kind table.Type
		a, b any
	}{
		{table.Duration, time.Nanosecond, 2 * time.Nanosecond},
		{table.DateTime, time.Unix(0, 1), time.Unix(0, 2)},
	} {
		input := &table.Table{
			Columns: []table.Column{
				{Name: "a", Type: tc.kind},
				{Name: "b", Type: tc.kind},
			},
			Rows: [][]any{{tc.a, tc.b}},
		}
		r := fieldRunner(t, input)
		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "comparison_failed", failure.Code)
			require.Contains(t, failure.Message, "точност")
		}
	}

	snap.DSL.Nodes[0] = sqlNode(
		"src",
		"orders",
		"SELECT make_timestamp_ns(1) a, make_timestamp_ns(2) b",
	)

	r := runner(t, pipeline.Config{}, nil)
	result, err := r.Run(t.Context(), snap)
	require.NoError(t, err)
	require.Equal(t, false, result.FinalTables["next"].Rows[0][2])
}
