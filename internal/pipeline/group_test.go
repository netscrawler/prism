package pipeline_test

import (
	"testing"

	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.04 № 037.
func TestGroupOrders(t *testing.T) {
	t.Parallel()

	const (
		orders  = "SELECT * FROM (VALUES ('B',2),('A',NULL),('B',NULL),(NULL,7),('B',2)) t(region,amount)"
		metrics = `,"aggregations":[{"func":"count","output":"orders_total"},{"func":"count","column":"amount","output":"filled"},{"func":"sum","column":"amount","output":"total"},{"func":"array_agg","column":"amount","output":"amounts"}]`
		grouped = `,"group_by":["region"]` + metrics
	)

	r := runner(t, pipeline.Config{}, nil)

	for _, tc := range []struct {
		component, options, suffix string
		rows                       [][]any
	}{
		{"xf.count", "", "", [][]any{{int64(5)}}},
		{"xf.count", "", " WHERE false", [][]any{{int64(0)}}},
		{"xf.groupby", grouped, "", [][]any{{"B", int64(3), int64(2), int64(4), "[2,null,2]"}, {"A", int64(1), int64(0), nil, "[null]"}, {nil, int64(1), int64(1), int64(7), "[7]"}}},
		{"xf.groupby", grouped, " WHERE false", [][]any{}},
		{"xf.groupby", metrics, "", [][]any{{int64(5), int64(3), int64(11), "[2,null,null,7,2]"}}},
		{"xf.groupby", metrics, " WHERE false", [][]any{{int64(0), int64(0), nil, nil}}},
	} {
		snap := fieldSnapshot(tc.component, `{"table":"orders"`+tc.options+"}")

		snap.DSL.Nodes[0] = sqlNode("src", "orders", orders+tc.suffix)
		require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		require.Equal(t, tc.rows, out.Rows)
		require.Equal(t, out, result.FinalTables["next"])
		require.Equal(
			t,
			pipeline.TablePreview{
				Name:     "result",
				Columns:  out.Columns,
				Rows:     out.Rows,
				RowCount: len(tc.rows),
			},
			preview.Tables[1],
		)

		if tc.component == "xf.count" {
			require.Equal(
				t,
				[]table.Column{{Name: "row_count", Type: table.Integer}},
				out.Columns,
			)
		} else {
			cols := []table.Column{
				{Name: "orders_total", Type: table.Integer},
				{Name: "filled", Type: table.Integer},
				{Name: "total", Type: table.Integer},
				{Name: "amounts", Type: table.String},
			}
			if tc.options == grouped {
				cols = append(
					[]table.Column{{Name: "region", Type: table.String}},
					cols...)
			}

			require.Equal(t, cols, out.Columns)
		}
	}
}

func TestGroupSamples(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	for component, options := range map[string]string{"xf.count": "", "xf.groupby": `,"group_by":[],"aggregations":[{"func":"count","output":"n"}]`} {
		snap := fieldSnapshot(component, `{"table":"orders"`+options+"}")

		snap.DSL.Nodes[1].Output = ""
		snap.SampleInputs = map[string][]byte{
			"src": []byte(
				`{"name":"orders","row_count":3,"columns":[{"name":"id","type":"integer"}],"rows":[[5],[4],[5]]}`,
			),
		}

		for range 2 {
			preview, err := r.Preview(t.Context(), snap, "fields")
			require.NoError(t, err)
			require.True(t, preview.Sampled)
			require.Equal(t, "fields", preview.Tables[1].Name)
			require.Equal(t, [][]any{{int64(3)}}, preview.Tables[1].Rows)
		}
	}
}

func TestGroupErrors(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.groupby",
		`{"table":"orders","aggregations":[{"func":"count","column":"secret","output":"n"}]}`,
	)
	ambiguous := fieldRunner(
		t,
		&table.Table{
			Columns: []table.Column{
				{Name: "secret", Type: table.String},
				{Name: "SECRET", Type: table.String},
			},
		},
	)
	_, err := ambiguous.Run(t.Context(), snap)

	var duplicate *pipeline.NodeError

	require.ErrorAs(t, err, &duplicate)
	require.Equal(t, "duplicate_field", duplicate.Code)

	for _, tc := range []struct{ keys, metrics string }{
		{`["secret","secret"]`, `{"func":"count","output":"n"}`},
		{`["secret"]`, `{"func":"count","output":"SECRET"}`},
		{`[]`, `{"func":"count","output":"n"},{"func":"count","output":"N"}`},
		{`[]`, `{"func":"sum","column":"secret","output":"n"}`},
		{`[]`, `{"func":"avg","column":"secret","output":"n"}`},
		{`[]`, `{"func":"count","column":"Secret","output":"n"}`},
		{`["unknown"]`, `{"func":"count","output":"n"}`},
	} {
		snap := fieldSnapshot(
			"xf.groupby",
			`{"table":"orders","group_by":`+tc.keys+`,"aggregations":[`+tc.metrics+"]}",
		)
		r := fieldRunner(
			t,
			&table.Table{
				Columns: []table.Column{{Name: "secret", Type: table.String}},
			},
		)
		_, pe := r.Preview(t.Context(), snap, "fields")
		_, re := r.Run(t.Context(), snap)

		for _, err := range []error{pe, re} {
			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.NotContains(t, err.Error(), "secret")
		}
	}
}
