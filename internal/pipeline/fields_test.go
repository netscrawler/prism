package pipeline_test

import (
	"context"
	"testing"

	"prism/internal/collector"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func fieldRunner(t *testing.T, input *table.Table) *pipeline.Runner {
	t.Helper()

	return runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				return input, nil
			},
		),
	})
}

func fieldSnapshot(component, props string) pipeline.Snapshot {
	return pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		httpSource("src", "orders"),
		{
			ID:         "fields",
			Component:  component,
			Inputs:     []string{"src"},
			Properties: []byte(props),
			Output:     "result",
		},
		sqlNode("next", "", "SELECT * FROM result", "fields"),
		sink("next"),
	}}}
}

// @D11.01.1 №037.
func TestFieldLists(t *testing.T) {
	t.Parallel()

	id := table.Column{Name: "id", Type: table.Integer}
	region := table.Column{Name: "region", Type: table.String}
	amount := table.Column{Name: "amount", Type: table.Number}
	paid := table.Column{Name: "paid", Type: table.Boolean}

	for _, tc := range []struct {
		component string
		columns   []table.Column
		rows      [][]any
	}{
		{"xf.project", []table.Column{paid, id}, [][]any{{true, int64(7)}, {false, int64(8)}}},
		{"xf.dropcol", []table.Column{region, amount}, [][]any{{"Север", 10.25}, {"Юг", nil}}},
		{"xf.reorder", []table.Column{paid, id, region, amount}, [][]any{{true, int64(7), "Север", 10.25}, {false, int64(8), "Юг", nil}}},
	} {
		t.Run(tc.component, func(t *testing.T) {
			t.Parallel()

			snap := fieldSnapshot(
				tc.component,
				`{"table":"orders","fields":["paid","id"]}`,
			)
			require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

			for _, empty := range []bool{false, true} {
				orders := func() *table.Table {
					data := &table.Table{
						Columns: []table.Column{id, region, amount, paid},
					}
					if !empty {
						data.Rows = [][]any{
							{int64(7), "Север", 10.25, true},
							{int64(8), "Юг", nil, false},
						}
					}

					return data
				}
				rows := tc.rows

				if empty {
					rows = [][]any{}
				}

				input := orders()
				r := fieldRunner(t, input)
				preview, err := r.Preview(t.Context(), snap, "fields")
				require.NoError(t, err)
				require.Len(t, preview.Tables, 2)
				require.Equal(
					t,
					pipeline.TablePreview{
						Name:     "result",
						Columns:  tc.columns,
						Rows:     rows,
						RowCount: len(rows),
					},
					preview.Tables[1],
				)

				result, err := r.Run(t.Context(), snap)
				require.NoError(t, err)

				output := result.Nodes["fields"].Tables["result"]
				require.Equal(
					t,
					&table.Table{Columns: tc.columns, Rows: rows},
					output,
				)
				require.Equal(t, tc.columns, result.FinalTables["next"].Columns)
				require.ElementsMatch(t, rows, result.FinalTables["next"].Rows)

				output.Columns[0].Name = "changed"
				if !empty {
					output.Rows[0][0] = nil
				}

				require.Equal(t, orders(), input)
			}
		})
	}
}

func TestFieldListFailures(t *testing.T) {
	t.Parallel()

	input := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.String}},
		Rows:    [][]any{{"sensitive"}},
	}

	const selectID = `{"table":"orders","fields":["id"]}`

	for _, tc := range []struct {
		data                   *table.Table
		component, props, code string
	}{
		{input, "xf.project", `{"table":"Orders","fields":["id"]}`, "table_not_found"},
		{input, "xf.reorder", `{"table":"orders","fields":["ID"]}`, "field_not_found"},
		{input, "xf.project", `{"table":"orders","fields":["id","id"]}`, "duplicate_field"},
		{input, "xf.dropcol", selectID, "empty_projection"},
		{&table.Table{Columns: append(input.Columns, input.Columns...)}, "xf.project", selectID, "duplicate_field"},
		{&table.Table{Columns: input.Columns, Rows: [][]any{{}}}, "xf.project", selectID, "invalid_row_width"},
		{&table.Table{Columns: input.Columns, Rows: [][]any{{"sensitive", nil}}}, "xf.project", selectID, "invalid_row_width"},
	} {
		r := fieldRunner(t, tc.data)
		snap := fieldSnapshot(tc.component, tc.props)
		_, previewErr := r.Preview(t.Context(), snap, "fields")
		_, runErr := r.Run(t.Context(), snap)

		for _, err := range []error{previewErr, runErr} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "fields", failure.NodeID)
			require.Equal(t, tc.code, failure.Code)
			require.NotContains(t, err.Error(), "sensitive")
		}
	}
}

func TestFieldListSample(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.project", `{"table":"orders","fields":["id"]}`)

	snap.SampleInputs = map[string][]byte{"src": []byte(`{
		"name":"orders","row_count":1,"rows":[[7,true]],
		"columns":[{"name":"id","type":"integer"},{"name":"paid","type":"boolean"}]
	}`)}

	for _, want := range []any{int64(7), true} {
		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Empty(t, preview.HTML)
		require.Equal(t, [][]any{{want}}, preview.Tables[1].Rows)

		snap.DSL.Nodes[1].Properties = []byte(
			`{"table":"orders","fields":["paid"]}`,
		)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := r.Preview(ctx, snap, "fields")
	require.ErrorIs(t, err, context.Canceled)
}
