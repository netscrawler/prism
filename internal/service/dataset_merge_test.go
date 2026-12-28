package service

import (
	"math"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestMergeDataset(t *testing.T) {
	t.Parallel()

	const high int64 = 1<<53 + 1

	columns := []table.Column{
		{Name: "id", Type: table.Integer},
		{Name: "seq", Type: table.Integer},
	}
	load := dsl.IncrementalLoad{Mode: "append", Cursor: "seq"}
	first := &table.Table{
		Columns: columns,
		Rows:    [][]any{{1, high}, {2, high - 1}},
	}
	got, pos, err := mergeDataset(load, nil, first, nil)
	require.NoError(t, err)
	require.Equal(t, high, pos)

	next := &table.Table{Columns: columns, Rows: [][]any{{2, 4}, {3, 5}}}

	got, pos, err = mergeDataset(load, got, next, pos)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{1, high}, {2, high - 1}, {2, 4}, {3, 5}},
		got.Rows,
	)
	require.Equal(t, high, pos)

	load.Mode, load.Key = "upsert", "id"

	old := &table.Table{Columns: columns, Rows: [][]any{{1, 1}, {int64(2), 2}}}

	got, pos, err = mergeDataset(load, old, next, int64(2))
	require.NoError(t, err)
	require.Equal(t, [][]any{{1, 1}, {2, 4}, {3, 5}}, got.Rows)
	require.Equal(t, int64(5), pos)

	got, pos, err = mergeDataset(load, got, &table.Table{Columns: columns}, pos)
	require.NoError(t, err)
	require.Equal(t, [][]any{{1, 1}, {2, 4}, {3, 5}}, got.Rows)
	require.Equal(t, int64(5), pos)
}

func TestMergeDatasetTime(t *testing.T) {
	t.Parallel()

	start := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	tomorrow := start.AddDate(0, 0, 1)
	load := dsl.IncrementalLoad{Mode: "upsert", Cursor: "updated", Key: "id"}

	for _, kind := range []table.Type{table.Date, table.DateTime} {
		columns := []table.Column{
			{Name: "id", Type: table.DateTime},
			{Name: "updated", Type: kind},
		}
		old := &table.Table{Columns: columns, Rows: [][]any{{start, start}}}
		row := []any{start.In(time.FixedZone("MSK", 3*3600)), tomorrow}
		next := &table.Table{Columns: columns, Rows: [][]any{row}}
		got, pos, err := mergeDataset(load, old, next, start)
		require.NoError(t, err)
		require.Equal(t, [][]any{row}, got.Rows)
		require.Equal(t, tomorrow, pos)

		if kind == table.DateTime {
			row[1] = tomorrow.Add(time.Nanosecond)
			_, _, err = mergeDataset(load, nil, next, nil)
			require.Error(t, err)
		}
	}
}

func TestMergeDatasetRejectsBadBatch(t *testing.T) {
	t.Parallel()

	load := dsl.IncrementalLoad{Mode: "upsert", Cursor: "seq", Key: "id"}
	columns := []table.Column{
		{Name: "id", Type: table.Number},
		{Name: "seq", Type: table.Integer},
	}

	for _, rows := range [][][]any{
		{{nil, 1}}, {{math.NaN(), 1}}, {{1., nil}}, {{1., 1}, {1., 2}}, {{1.}},
	} {
		_, _, err := mergeDataset(
			load,
			nil,
			&table.Table{Columns: columns, Rows: rows},
			nil,
		)
		require.Error(t, err)
	}
}
