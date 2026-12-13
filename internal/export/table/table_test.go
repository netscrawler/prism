package table

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/stretchr/testify/require"
)

func TestToCEL(t *testing.T) {
	t.Parallel()

	env, err := cel.NewEnv(cel.Variable("value", cel.DynType))
	require.NoError(t, err)

	tests := []struct {
		name string
		kind Type
		cell any
		expr string
	}{
		{"string", String, "отчёт", `value == "отчёт"`},
		{
			"integer",
			Integer,
			int64(9007199254740993),
			"value == 9007199254740993",
		},
		{"number", Number, 1.25, "type(value) == double && value * 2.0 == 2.5"},
		{"boolean", Boolean, true, "type(value) == bool && value"},
		{
			"date",
			Date,
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			`value == timestamp("2026-01-01T00:00:00Z")`,
		},
		{
			"datetime с поясом",
			DateTime,
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("MSK", 3*60*60)),
			`value > timestamp("2025-12-31T20:59:59Z") && value == timestamp("2025-12-31T21:00:00Z")`,
		},
		{
			"duration",
			Duration,
			time.Hour + 30*time.Minute,
			`value == duration("90m")`,
		},
		{"null", Number, nil, "value == null"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ast, issues := env.Compile(tt.expr)
			require.NoError(t, issues.Err())

			program, err := env.Program(ast)
			require.NoError(t, err)

			result, _, err := program.ContextEval(t.Context(), map[string]any{
				"value": ToCEL(tt.kind, tt.cell),
			})
			require.NoError(t, err)
			require.Equal(t, types.True, result)
		})
	}
}

func TestToCELRejectsWrongType(t *testing.T) {
	t.Parallel()

	require.True(t, types.IsError(ToCEL(Integer, 1.25)))
	require.True(t, types.IsError(ToCEL(Type("unknown"), nil)))
}

func TestTableColumnOrder(t *testing.T) {
	t.Parallel()

	table := Table{
		Columns: []Column{
			{Name: "b", Type: String},
			{Name: "a", Type: Integer},
		},
		Rows: [][]any{{"first", int64(2)}},
	}
	data, err := json.Marshal(table)
	require.NoError(t, err)
	require.JSONEq(
		t,
		`{"columns":[{"name":"b","type":"string"},{"name":"a","type":"integer"}],"rows":[["first",2]]}`,
		string(data),
	)
}
