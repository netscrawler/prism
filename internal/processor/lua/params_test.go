package lua

import (
	"testing"
	"time"

	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestRunTablesReadsParameters(t *testing.T) {
	t.Parallel()

	msk := time.FixedZone("MSK", 3*60*60)
	day := time.Date(2026, time.December, 15, 0, 0, 0, 0, msk)
	parameters := &table.Table{
		Columns: []table.Column{
			{Name: "region", Type: table.String},
			{Name: "count", Type: table.Integer},
			{Name: "enabled", Type: table.Boolean},
			{Name: "factor", Type: table.Number},
			{Name: "day", Type: table.Date},
			{Name: "start", Type: table.DateTime},
			{Name: "optional", Type: table.String},
		},
		Rows: [][]any{
			{"msk", int64(9223372036854775807), false, 1.5, day, day, nil},
		},
	}
	outputs, err := RunTables(t.Context(), `
		assert(params.region == "msk")
		assert(params.count == "9223372036854775807")
		assert(params.enabled == false and params.factor == 1.5)
		assert(params.day == "2026-12-15")
		assert(params.start == "2026-12-14T21:00:00Z")
		assert(params.optional == nil)
		assert(getmetatable(params) == false)
		return {}
	`, nil, parameters)
	require.NoError(t, err)
	require.Empty(t, outputs)
}

func TestRunTablesRejectsParameterAssignment(t *testing.T) {
	t.Parallel()

	parameters := &table.Table{
		Columns: []table.Column{{Name: "region", Type: table.String}},
		Rows:    [][]any{{"msk"}},
	}
	_, err := RunTables(
		t.Context(),
		`params.region = "spb"; return {}`,
		nil,
		parameters,
	)
	require.ErrorContains(t, err, "params is read-only")
}

func TestRunTablesKeepsOrdinaryTablesMutable(t *testing.T) {
	t.Parallel()

	_, err := RunTables(t.Context(), `
		local values = {3, 1}
		rawset(values, "region", "msk")
		assert(values.region == "msk")
		table.insert(values, 2)
		table.sort(values)
		assert(table.remove(values) == 3)
		assert(values[1] == 1 and values[2] == 2)
		return {}
	`, nil, nil)
	require.NoError(t, err)
}
