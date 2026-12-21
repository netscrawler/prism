package lua

import (
	"math"
	"testing"
	"time"

	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
	luaEngine "github.com/yuin/gopher-lua"
)

func TestReportTablesRoundTrip(t *testing.T) {
	t.Parallel()

	state := luaEngine.NewState()
	defer state.Close()

	date := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	stamp := date.Add(time.Second + time.Nanosecond)
	input := &table.Table{
		Columns: []table.Column{
			{Name: "z", Type: table.Integer},
			{Name: "a", Type: table.String},
			{Name: "cost", Type: table.Number},
			{Name: "valid", Type: table.Boolean},
			{Name: "day", Type: table.Date},
			{Name: "stamp", Type: table.DateTime},
			{Name: "elapsed", Type: table.Duration},
		},
		Rows: [][]any{
			{int64(math.MaxInt64), nil, 1.0, false, date, stamp, time.Second},
			{int64(42), "order", nil, nil, nil, nil, nil},
		},
	}

	encoded := tablesToLua(state, map[string]*table.Table{"example": input})
	state.SetGlobal("inputs", encoded)
	require.NoError(t, state.DoString(`
		assert(inputs.example.columns[1].name == "z")
		assert(inputs.example.rows[1][2] == nil)
		assert(inputs.example.rows[1][3] == 1)
		assert(inputs.example.records[2].a == "order")
		assert(inputs.example.records[2].z == 42)
	`))

	decoded, err := tablesFromLua(encoded, nil)
	require.NoError(t, err)
	require.Equal(t, input, decoded["example"])
}

func TestReportTablesInferTypesAndOrder(t *testing.T) {
	t.Parallel()

	state := luaEngine.NewState()
	defer state.Close()

	require.NoError(t, state.DoString(`
		return { top = {
			{ z = 1, total = 2 },
			{ total = 2.5, a = false }
		}, rest = {{ title = "test" }} }
	`))

	outputs, err := tablesFromLua(state.Get(-1), nil)
	require.NoError(t, err)
	require.Equal(t, &table.Table{
		Columns: []table.Column{
			{Name: "z", Type: table.Integer},
			{Name: "total", Type: table.Number},
			{Name: "a", Type: table.Boolean},
		},
		Rows: [][]any{{int64(1), float64(2), nil}, {nil, 2.5, false}},
	}, outputs["top"])
	require.Equal(t, &table.Table{
		Columns: []table.Column{{Name: "title", Type: table.String}},
		Rows:    [][]any{{"test"}},
	}, outputs["rest"])
}

func TestReportTablesRejectInvalidOutput(t *testing.T) {
	t.Parallel()

	for _, script := range []string{
		`return { broken = { [3] = { a = 1 } } }`,
		`return { broken = { columns = {{name="a", type="integer"}}, rows = {{[2] = 1}} } }`,
		`return { broken = { columns = {{name="a", type="integer"}}, rows = {{false}} } }`,
		`return { broken = { columns = {{name="a", type="invalid"}}, rows = {} } }`,
		`local row = {}; row.a = row; return { broken = { row } }`,
	} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()

			state := luaEngine.NewState()
			defer state.Close()

			require.NoError(t, state.DoString(script))

			_, err := tablesFromLua(state.Get(-1), nil)
			require.Error(t, err)
		})
	}
}
