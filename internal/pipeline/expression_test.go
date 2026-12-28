package pipeline_test

import (
	"context"
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.02.2 №037.
func TestNewColumn(t *testing.T) {
	t.Parallel()

	const (
		calculated = `{"table":"orders","column":"total","target_type":"decimal","expression":{"op":"mul","left":{"op":"add","left":{"column":"qty"},"right":{"type":"int64","value":"1"}},"right":{"type":"decimal","value":"1.23445"}}}`
		filled     = `{"table":"orders","column":"label","target_type":"string","values":[{"column":"name"},{"type":"string","value":"Гость"}]}`
	)

	for _, tc := range []struct {
		component, props, field, physical string
		values                            []any
	}{
		{"xf.addcol", calculated, "total", "DECIMAL(18,4)", []any{"3.7034", nil}},
		{"xf.coalesce", filled, "label", "VARCHAR", []any{"Гость", ""}},
	} {
		snap := fieldSnapshot(tc.component, tc.props)

		snap.DSL.Nodes[2] = sqlNode(
			"next",
			"",
			"SELECT typeof("+tc.field+") FROM result LIMIT 1",
			"fields",
		)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		input := &table.Table{
			Columns: []table.Column{
				{Name: "qty", Type: table.Integer},
				{Name: "name", Type: table.String},
			},
			Rows: [][]any{{int64(2), nil}, {nil, ""}},
		}
		r := fieldRunner(t, input)

		for _, n := range []int{2, 0} {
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
			require.Len(t, out.Rows, n)
			require.Equal(t, tc.field, out.Columns[2].Name)
			require.Equal(t, input.Columns, out.Columns[:2])

			for i, row := range out.Rows {
				require.Equal(t, input.Rows[i], row[:2])
				require.Equal(t, tc.values[i], row[2])
				require.Equal(
					t,
					tc.physical,
					result.FinalTables["next"].Rows[0][0],
				)
			}
		}
	}
}

func TestNewColumnErrors(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.String}},
		Rows:    [][]any{{"sensitive"}},
	}
	for _, tc := range []struct{ props, code string }{
		{`"column":"ID","values":[{"column":"id"}]`, "duplicate_field"},
		{`"column":"n","values":[{"column":"ID"}]`, "field_not_found"},
		{`"column":"n","values":[{"column":"id"},{"column":"missing"}]`, "field_not_found"},
		{`"column":"n","on_error":"fail","values":[{"column":"id"}]`, "expression_failed"},
	} {
		snap := fieldSnapshot(
			"xf.coalesce",
			`{"table":"orders","target_type":"int64",`+tc.props+"}",
		)
		r := fieldRunner(t, input)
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

func TestExpressionSample(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot(
		"xf.addcol",
		`{"table":"orders","column":"half","target_type":"int64","rounding":"half_even","expression":{"op":"div","left":{"column":"id"},"right":{"type":"int32","value":"2"}}}`,
	)

	snap.SampleInputs = map[string][]byte{
		"src": []byte(
			`{"name":"orders","row_count":1,"columns":[{"name":"id","type":"integer"}],"rows":[[5]]}`,
		),
	}

	for range 2 {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(t, [][]any{{int64(5), int64(2)}}, preview.Tables[1].Rows)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}
