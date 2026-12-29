package artifact

import (
	"bytes"
	"io"
	"testing"
	"time"

	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestTableRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 123, time.UTC)
	data := &table.Table{
		Columns: []table.Column{
			{Name: "id", Type: table.Integer},
			{Name: "amount", Type: table.Number},
			{Name: "text", Type: table.String},
			{Name: "enabled", Type: table.Boolean},
			{Name: "at", Type: table.DateTime},
			{Name: "elapsed", Type: table.Duration},
			{Name: "day", Type: table.Date},
		},
		Rows: [][]any{
			{
				int64(9007199254740993),
				1.23456789012345,
				"a\nb",
				false,
				now,
				-time.Nanosecond,
				now.Truncate(time.Hour),
			},
			{nil, nil, nil, nil, nil, nil, nil},
		},
	}
	file, err := NewTable(t.Context(), "output", "payments", data, 1024)
	require.NoError(t, err)

	result, err := ReadTable(t.Context(), bytes.NewReader(file.Bytes), 2)
	require.NoError(t, err)
	require.Equal(t, data, result)

	result, err = ReadTable(t.Context(), bytes.NewReader(file.Bytes), 1)
	require.NoError(t, err)
	require.Equal(t, data.Rows[:1], result.Rows)
}

func TestTableEncodingStopsAtBudget(t *testing.T) {
	data := &table.Table{
		Columns: []table.Column{{Name: "value", Type: table.String}},
		Rows:    [][]any{{"first"}},
	}
	file, err := NewTable(t.Context(), "out", "q", data, 1024)
	require.NoError(t, err)

	limit := int64(len(file.Bytes))

	_, err = NewTable(t.Context(), "out", "q", data, limit)
	require.NoError(t, err)

	// Сериализация должна остановиться до второй строки с недопустимым значением.
	data.Rows = append(data.Rows, []any{func() {}})
	for _, size := range []int64{0, limit - 1} {
		_, err = NewTable(t.Context(), "out", "q", data, size)
		require.ErrorIs(t, err, io.ErrShortBuffer)
	}
}
