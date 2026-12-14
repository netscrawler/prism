package table_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"support_bot/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestFromMapsPreservesSourceOrder(t *testing.T) {
	t.Parallel()

	var rows []map[string]any

	decoder := json.NewDecoder(
		strings.NewReader(`[{"b":2,"a":1},{"z":4,"c":3},{"d":5}]`),
	)
	decoder.UseNumber()
	require.NoError(t, decoder.Decode(&rows))

	got, err := table.FromMaps(rows, []string{"b", "a"})
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "b", Type: table.Integer},
		{Name: "a", Type: table.Integer},
		{Name: "c", Type: table.Integer},
		{Name: "z", Type: table.Integer},
		{Name: "d", Type: table.Integer},
	}, got.Columns)
	require.Equal(t, [][]any{
		{int64(2), int64(1), nil, nil, nil},
		{nil, nil, int64(3), int64(4), nil},
		{nil, nil, nil, nil, int64(5)},
	}, got.Rows)

	unnamed, err := table.FromMaps(rows, nil)
	require.NoError(t, err)
	require.Equal(t, "a", unnamed.Columns[0].Name)
	require.Equal(t, "b", unnamed.Columns[1].Name)
	require.Equal(t, "d", unnamed.Columns[4].Name)

	empty, err := table.FromMaps(nil, []string{"b", "a"})
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{
			{Name: "b", Type: table.String},
			{Name: "a", Type: table.String},
		},
		empty.Columns,
	)
	require.Empty(t, empty.Rows)
}

func TestFromMapsCanonicalValues(t *testing.T) {
	t.Parallel()

	stamp := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	rows := []map[string]any{
		{
			"number":   nil,
			"integer":  uint32(9),
			"mixed":    true,
			"date":     "2026-12-14",
			"time":     stamp,
			"duration": time.Second,
		},
		{
			"number":  int32(7),
			"integer": json.Number("9007199254740993"),
			"mixed":   []int{1, 2},
		},
		{"number": json.Number("1.25"), "mixed": "text"},
		{"number": float32(0.5), "mixed": map[string]any{"b": 2, "a": 1}},
	}

	got, err := table.FromMaps(
		rows,
		[]string{
			"number",
			"integer",
			"mixed",
			"date",
			"time",
			"duration",
			"null",
		},
	)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "number", Type: table.Number},
		{Name: "integer", Type: table.Integer},
		{Name: "mixed", Type: table.String},
		{Name: "date", Type: table.String},
		{Name: "time", Type: table.DateTime},
		{Name: "duration", Type: table.Duration},
		{Name: "null", Type: table.String},
	}, got.Columns)
	require.Equal(t, [][]any{
		{nil, int64(9), "true", "2026-12-14", stamp, time.Second, nil},
		{7.0, int64(9007199254740993), "[1,2]", nil, nil, nil, nil},
		{1.25, nil, "text", nil, nil, nil, nil},
		{0.5, nil, `{"a":1,"b":2}`, nil, nil, nil, nil},
	}, got.Rows)
}

func TestFromMapsInvalidValue(t *testing.T) {
	t.Parallel()

	_, err := table.FromMaps([]map[string]any{{"data": []byte{1}}}, nil)
	require.ErrorContains(t, err, `row 1, column "data": BLOB`)

	_, err = table.FromMaps(nil, []string{"same", "same"})
	require.ErrorContains(t, err, `duplicate column "same"`)
}
