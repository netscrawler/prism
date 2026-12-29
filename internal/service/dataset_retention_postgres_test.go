package service

import (
	"path/filepath"
	"strings"
	"testing"

	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetRetention(t *testing.T) {
	testDatasetStorage(t, testDatasetRetention)
}

func testDatasetRetention(t *testing.T, f datasetQueryFixture) {
	t.Helper()

	m := f.manager
	q := DatasetQuery{Table: "orders"}

	f.publish(
		f.root,
		2,
		strings.Replace(
			ordersGraph,
			"{",
			`{"cache":{"ttl_seconds":60},"retention":{"max_versions":2,"max_age_seconds":3600},`,
			1,
		),
	)
	f.exec(
		"insert into dataset_connections select $1,id,true from connections where name='pg'",
		f.root,
	)

	refresh := func() {
		t.Helper()

		f.collector.release <- nil

		require.NoError(t, m.RefreshResult(f.owner, m.resultDir, f.root, q))
	}
	history := func(n int) []DatasetResultVersion {
		t.Helper()

		items, err := m.ResultHistory(f.owner, f.root, q)
		require.NoError(t, err)
		require.Len(t, items, n)

		for i, item := range items {
			require.Equal(t, i == 0, item.Current)
		}

		return items
	}
	file := func(id int64) uuid.UUID {
		t.Helper()

		var key uuid.UUID

		require.NoError(
			t,
			m.pool.QueryRow(f.owner, "select file_id from dataset_results where id=$1", id).
				Scan(&key),
		)

		return key
	}
	removed := func(id int64, key uuid.UUID) {
		t.Helper()

		var exists bool

		require.NoError(
			t,
			m.pool.QueryRow(f.owner, "select exists(select from dataset_results where id=$1)", id).
				Scan(&exists),
		)
		require.False(t, exists)

		if m.resultDir != "" {
			require.NoFileExists(
				t,
				filepath.Join(m.resultDir, key.String()+".parquet"),
			)

			return
		}

		require.NoError(
			t,
			m.pool.QueryRow(f.owner, "select to_regclass($1) is not null", externalTable(key).Sanitize()).
				Scan(&exists),
		)
		require.False(t, exists)
	}

	refresh()

	first := history(1)[0].ID
	key := file(first)

	refresh()
	refresh()
	removed(first, key)

	older := history(2)[1].ID

	key = file(older)
	f.exec(
		"update dataset_results set created_at=now()-interval '2 hours' where id=$1",
		older,
	)

	current := history(1)[0]

	require.ErrorIs(
		t,
		m.RestoreResult(f.owner, f.root, q, older),
		models.ErrNotFound,
	)
	refresh()
	removed(older, key)
	require.NoError(t, m.RestoreResult(f.owner, f.root, q, current.ID))

	restored := history(2)[0]
	require.Greater(t, restored.ID, current.ID)
	require.True(t, current.CreatedAt.Equal(restored.CreatedAt))

	got, err := m.Query(f.viewer, f.root, q)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(3)}}, got.Rows)
	require.Equal(t, int32(4), f.collector.calls.Load())

	f.exec(
		"update dataset_results set checksum='bad' where id<>$1",
		restored.ID,
	)
	require.Error(t, m.RestoreResult(f.owner, f.root, q, history(2)[1].ID))
	require.Equal(t, restored.ID, history(2)[0].ID)
	f.exec("update dataset_results set created_at=now()-interval '2 hours'")
	require.Equal(t, restored.ID, history(1)[0].ID)

	key = file(restored.ID)

	run, err := m.planDataset(f.owner, f.root, q)
	require.NoError(t, err)

	previous, err := m.q.CurrentDatasetResult(f.owner, run.key())
	require.NoError(t, err)
	refresh()
	// Версия вторая по счёту, удаляется только по возрасту.
	removed(restored.ID, key)

	latest := history(1)[0]
	data, err := m.readCurrent(f.owner, m.resultDir, run, &previous)
	require.NoError(t, err)
	require.Equal(t, latest.ID, previous.ID)
	require.Equal(t, [][]any{{int64(5)}}, data.Rows)
	f.exec(
		"update dataset_connections set approved=false where dataset_id=$1",
		f.root,
	)

	_, err = m.ResultHistory(f.owner, f.root, q)
	require.Error(t, err)
	require.Error(t, m.RestoreResult(f.owner, f.root, q, latest.ID))
}
