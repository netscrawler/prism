package duck_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

func TestParquet(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	day := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	data := &table.Table{Columns: []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: "имя\"", Type: table.String},
		{Name: "amount", Type: table.Number},
		{Name: "active", Type: table.Boolean},
		{Name: "date", Type: table.Date},
		{Name: "updated", Type: table.DateTime},
		{Name: "elapsed", Type: table.Duration},
	}, Rows: [][]any{
		{
			int64(9007199254740993),
			"тест",
			3.25,
			true,
			day,
			day.Add(time.Nanosecond),
			-time.Minute + time.Nanosecond,
		},
		make([]any, 7),
		{
			nil,
			nil,
			nil,
			nil,
			nil,
			time.Date(9999, 12, 31, 0, 0, 0, 1, time.UTC),
			nil,
		},
	}}

	for _, name := range []string{"a'b.parquet", "empty.parquet"} {
		path := filepath.Join(t.TempDir(), name)
		require.NoError(t, duck.WriteParquet(ctx, path, data))

		got, err := duck.ReadParquet(ctx, path, data.Columns)
		require.NoError(t, err)
		require.Equal(t, data, got)

		_, err = duck.ReadParquet(ctx, path, data.Columns[:1])
		require.Error(t, err)
		require.NoError(t, os.Truncate(path, 4))

		got, err = duck.ReadParquet(ctx, path, data.Columns)
		require.Error(t, err)
		require.Nil(t, got)

		data.Rows = [][]any{}
	}
}
