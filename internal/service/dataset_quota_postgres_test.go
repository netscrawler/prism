package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"prism/internal/artifact"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetQuota(t *testing.T) {
	testDatasetStorage(t, testDatasetQuota)
}

func testDatasetQuota(t *testing.T, f datasetQueryFixture) {
	t.Helper()

	m := f.manager
	q := DatasetQuery{Table: "orders"}

	f.publish(f.root, 2, strings.Replace(ordersGraph, "{",
		`{"cache":{"ttl_seconds":60},"retention":{"max_versions":2},`, 1))
	f.exec(
		"insert into dataset_connections select $1,id,true from connections where name='pg'",
		f.root,
	)

	used := func() int64 {
		t.Helper()

		size, err := m.q.ArtifactStorageUsedBytes(f.owner)
		require.NoError(t, err)

		return size
	}
	refresh := func(id uuid.UUID) error {
		f.collector.release <- nil

		return m.RefreshResult(f.owner, m.resultDir, id, q)
	}

	// Часть общей квоты уже занята артефактами.
	f.exec("update storage_usage set used_bytes=100")

	if m.resultDir == "" {
		m.maxBytes = 100

		require.NoError(t, refresh(f.root))
		require.EqualValues(t, 100, used())

		return
	}

	require.NoError(t, refresh(f.root))

	run, err := m.planDataset(f.owner, f.root, q)
	require.NoError(t, err)

	first, err := m.q.CurrentDatasetResult(f.owner, run.key())
	require.NoError(t, err)

	path := filepath.Join(
		m.resultDir,
		uuid.UUID(first.FileID.Bytes).String()+".parquet",
	)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, info.Size(), first.SizeBytes)
	require.Equal(t, 100+first.SizeBytes, used())

	m.maxBytes = used()

	require.ErrorIs(t, refresh(f.root), artifact.ErrStorageFull)

	current, err := m.q.CurrentDatasetResult(f.owner, run.key())
	require.NoError(t, err)
	require.Equal(t, first, current)

	files, err := os.ReadDir(m.resultDir)
	require.NoError(t, err)
	require.Len(t, files, 1)

	m.maxBytes += first.SizeBytes

	results := make(chan error, 2)

	for _, id := range []uuid.UUID{f.root, f.child} {
		go func() { results <- refresh(id) }()
	}

	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}

	require.NoError(t, a)
	require.ErrorIs(t, b, artifact.ErrStorageFull)
	require.Equal(t, m.maxBytes, used())

	require.NoError(t, m.Retire(f.owner, f.child, 1, true))
	// Вторая версия замещается в пределах остатка даже при полной квоте.
	require.NoError(t, refresh(f.root))
	require.NoError(t, refresh(f.root))
	require.NoFileExists(t, path)
	require.Equal(t, m.maxBytes, used())

	require.NoError(t, m.Retire(f.owner, f.root, 1, false))
	require.Equal(t, m.maxBytes, used())

	files, err = os.ReadDir(m.resultDir)
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.NoError(t, m.Retire(f.owner, f.root, 2, true))

	files, err = os.ReadDir(m.resultDir)
	require.NoError(t, err)
	require.Empty(t, files)
	require.EqualValues(t, 100, used())
}
