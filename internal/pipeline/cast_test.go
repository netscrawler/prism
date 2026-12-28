package pipeline_test

import (
	"fmt"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

// @D11.02.1 №037.
func TestCastFields(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.cast",
		`{"table":"orders","on_error":"fail","casts":[
		{"column":"amount","target_type":"decimal","on_error":"null"},
		{"column":"day","target_type":"date","format":"%d/%m/%Y","on_error":"null"},
		{"column":"stamp","target_type":"timestamp","format":"%d.%m.%Y %H:%M"},
		{"column":"count","target_type":"int32","on_error":"null"},
		{"column":"big","target_type":"int64","on_error":"null"},
		{"column":"rate","target_type":"float32"},
		{"column":"total","target_type":"float64"},
		{"column":"paid","target_type":"bool"},
		{"column":"doc","target_type":"json"},
		{"column":"text","target_type":"string"}
	]}`,
	)

	snap.DSL.Nodes[2] = sqlNode(
		"next",
		"",
		`SELECT typeof(amount), amount::VARCHAR,
		typeof(day), typeof(stamp), typeof(count), typeof(big), typeof(rate),
		typeof(total), typeof(paid), typeof(doc), typeof(text)
		FROM result WHERE id = 'a'`,
		"fields",
	)

	input := &table.Table{}

	for _, name := range []string{"id", "amount", "day", "stamp", "count", "big", "rate", "total", "paid", "doc", "text"} {
		input.Columns = append(
			input.Columns,
			table.Column{Name: name, Type: table.String},
		)
	}

	input.Rows = [][]any{
		{
			"a",
			"99999999999999.12345",
			"28/12/2026",
			"28.12.2026 09:15",
			"-2.5",
			"9223372036854775807",
			"1.5",
			"2.75",
			"true",
			`{"a":1}`,
			"hello",
		},
		{
			"b",
			"99999999999999.99995",
			"bad",
			nil,
			"2147483648",
			"9223372036854775808",
			nil,
			nil,
			nil,
			nil,
			nil,
		},
	}

	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	r := fieldRunner(t, input)
	want := [][]any{
		{
			"a",
			"99999999999999.1235",
			time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 12, 28, 9, 15, 0, 0, time.UTC),
			int64(-3),
			int64(9223372036854775807),
			1.5,
			2.75,
			true,
			`{"a":1}`,
			"hello",
		},
		{"b", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil},
	}

	for _, rows := range []int{2, 0} {
		input.Rows = input.Rows[:rows]

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)

		result, err := r.Run(t.Context(), snap)
		require.NoError(t, err)

		out := result.Nodes["fields"].Tables["result"]
		require.Equal(t, want[:rows], out.Rows)
		require.Equal(
			t,
			pipeline.TablePreview{
				Name:     "result",
				Columns:  out.Columns,
				Rows:     out.Rows,
				RowCount: rows,
			},
			preview.Tables[1],
		)

		for i, col := range out.Columns {
			require.Equal(t, input.Columns[i].Name, col.Name)
		}

		require.Equal(t, table.String, out.Columns[1].Type)
		require.Equal(t, table.Integer, out.Columns[4].Type)

		if rows > 0 {
			require.Equal(
				t,
				[][]any{
					{
						"DECIMAL(18,4)",
						"99999999999999.1235",
						"DATE",
						"TIMESTAMP",
						"INTEGER",
						"BIGINT",
						"FLOAT",
						"DOUBLE",
						"BOOLEAN",
						"JSON",
						"VARCHAR",
					},
				},
				result.FinalTables["next"].Rows,
			)
			require.Equal(t, "99999999999999.12345", input.Rows[0][1])
			require.Equal(t, table.String, input.Columns[4].Type)
		}
	}
}

func TestCastSampleRounding(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	snap := fieldSnapshot("xf.cast", "")

	snap.SampleInputs = map[string][]byte{"src": []byte(`{
		"name":"orders","row_count":3,"rows":[["-2.5"],["2.5"],["bad"]],
		"columns":[{"name":"amount","type":"string"}]
	}`)}

	for _, tc := range []struct {
		mode               string
		negative, positive int64
	}{
		{"half_away", -3, 3},
		{"half_even", -2, 2},
		{"trunc", -2, 2},
		{"floor", -3, 2},
		{"ceil", -2, 3},
	} {
		snap.DSL.Nodes[1].Properties = fmt.Appendf(
			nil,
			`{"table":"orders","casts":[{"column":"amount","target_type":"int64","rounding":%q}]}`,
			tc.mode,
		)

		preview, err := r.Preview(t.Context(), snap, "fields")
		require.NoError(t, err)
		require.True(t, preview.Sampled)
		require.Equal(
			t,
			[][]any{{tc.negative}, {tc.positive}, {nil}},
			preview.Tables[1].Rows,
			tc.mode,
		)
	}
}

func TestCastPreservesOtherDecimal(t *testing.T) {
	t.Parallel()

	snap := fieldSnapshot(
		"xf.cast",
		`{"table":"orders","casts":[{"column":"amount","target_type":"decimal"}]}`,
	)

	snap.DSL.Nodes[2] = dsl.Node{
		ID:        "next",
		Component: "xf.cast",
		Inputs:    []string{"fields"},
		Output:    "typed",
		Properties: []byte(
			`{"table":"result","casts":[{"column":"n","target_type":"int32"}]}`,
		),
	}

	r := fieldRunner(t, &table.Table{
		Columns: []table.Column{
			{Name: "amount", Type: table.String},
			{Name: "n", Type: table.String},
			{Name: "duration", Type: table.Duration},
		},
		Rows: [][]any{{"99999999999999.1234", "1", time.Nanosecond}},
	})
	result, err := r.Run(t.Context(), snap)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{"99999999999999.1234", int64(1), time.Nanosecond}},
		result.FinalTables["typed"].Rows,
	)
}
