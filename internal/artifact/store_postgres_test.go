package artifact

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/layout"
	"prism/internal/pipeline"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPostgresArtifactBatchRollbackAndOrphanCleanup(t *testing.T) {
	s, pool := newTestStore(t, 100)
	runID := uuid.New()

	_, err := pool.Exec(t.Context(), `
		alter table artifacts add constraint reject_test_file check (name <> 'reject.txt')
	`)
	require.NoError(t, err)

	files := []pipeline.Artifact{testFile("ok.txt"), testFile("reject.txt")}

	files[1].Format = TableFormat

	err = s.Publish(t.Context(), runID, files, time.Now().Add(time.Hour))
	require.ErrorContains(t, err, "reject_test_file")

	rows, err := sqlcgen.New(pool).ListArtifactPaths(t.Context())
	require.NoError(t, err)
	require.Empty(t, rows)
	require.Zero(t, usedStorage(t, pool))

	root := filepath.Join(s.path, artifactDir, runID.String())
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, entries)

	orphan := filepath.Join(root, uuid.NewString())
	stage := filepath.Join(s.path, tempDir, runID.String())

	require.NoError(t, os.WriteFile(orphan, []byte("orphan"), 0o600))
	require.NoError(t, os.MkdirAll(stage, 0o700))
	require.NoError(
		t,
		os.WriteFile(filepath.Join(stage, "partial"), nil, 0o600),
	)

	deleted, err := s.Cleanup(t.Context())
	require.NoError(t, err)
	require.Zero(t, deleted)
	require.NoFileExists(t, orphan)
	require.NoDirExists(t, stage)
	require.Zero(t, usedStorage(t, pool))
}

func TestPostgresArtifactParallelQuotaAndExpiration(t *testing.T) {
	file := testFile("report.txt")
	size := int64(len(file.Bytes))
	s, pool := newTestStore(t, size)
	now := time.Now()
	start := make(chan struct{})
	results := make(chan error, 2)

	for range 2 {
		go func() {
			<-start

			results <- s.Publish(
				t.Context(), uuid.New(), []pipeline.Artifact{file}, now.Add(-time.Hour),
			)
		}()
	}

	close(start)

	result := [2]error{<-results, <-results}
	if result[0] == nil {
		result[0], result[1] = result[1], result[0]
	}

	require.ErrorIs(t, result[0], ErrStorageFull)
	require.NoError(t, result[1])
	require.Equal(t, size, usedStorage(t, pool))

	metadata, key := loadTestArtifact(t, pool)
	f, err := s.Open(metadata, now)
	require.Nil(t, f)
	require.ErrorIs(t, err, ErrExpired)

	_, err = pool.Exec(t.Context(), `
		insert into runs (id, kind, state) values ($1, 'telegram', 'running')
	`, key.RunID)
	require.NoError(t, err)

	deleted, err := s.Cleanup(t.Context())
	require.NoError(t, err)
	require.Zero(t, deleted)
	require.Equal(t, size, usedStorage(t, pool))

	_, err = pool.Exec(t.Context(), "delete from runs where id = $1", key.RunID)
	require.NoError(t, err)

	deleted, err = s.Cleanup(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)

	_, err = sqlcgen.New(pool).GetRunArtifact(t.Context(), key)
	require.ErrorIs(t, err, pgx.ErrNoRows)
	require.Zero(t, usedStorage(t, pool))
}

func TestPostgresArtifactCommitOutcomeUnknown(t *testing.T) {
	s, pool := newTestStore(t, 100)

	s.pool = ambiguousCommitPool{pool}

	file := testFile("report.txt")
	now := time.Now()

	err := s.Publish(
		t.Context(),
		uuid.New(),
		[]pipeline.Artifact{file},
		now.Add(time.Hour),
	)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.ErrorIs(t, err, ErrPublicationUnknown)

	s.pool = pool

	deleted, err := s.Cleanup(t.Context())
	require.NoError(t, err)
	require.Zero(t, deleted)
	require.EqualValues(t, len(file.Bytes), usedStorage(t, pool))

	metadata, _ := loadTestArtifact(t, pool)
	f, err := s.Open(metadata, now)
	require.NoError(t, err)

	body, err := io.ReadAll(f)
	require.NoError(t, errors.Join(err, f.Close()))
	require.Equal(t, file.Bytes, body)

	name := filepath.Join(s.path, storedPath(metadata.RunID, metadata.ID))
	require.NoError(t, os.Remove(name))

	_, err = s.Open(metadata, now)
	require.ErrorIs(t, err, ErrUnavailable)
}

type ambiguousCommitPool struct{ db.TxBeginner }

func (p ambiguousCommitPool) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := p.TxBeginner.Begin(ctx)
	if err != nil {
		return nil, err
	}

	return ambiguousCommitTx{tx}, nil
}

type ambiguousCommitTx struct{ pgx.Tx }

func (tx ambiguousCommitTx) Commit(ctx context.Context) error {
	if err := tx.Tx.Commit(ctx); err != nil {
		return err
	}

	return io.ErrUnexpectedEOF
}

func newTestStore(t *testing.T, quota int64) (*Store, *pgxpool.Pool) {
	t.Helper()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	s := NewStore(pool, t.TempDir(), quota)
	require.NoError(t, s.Prepare())

	return s, pool
}

func loadTestArtifact(t *testing.T, pool *pgxpool.Pool) (
	sqlcgen.Artifact, sqlcgen.GetRunArtifactParams,
) {
	t.Helper()

	q := sqlcgen.New(pool)
	paths, err := q.ListArtifactPaths(t.Context())
	require.NoError(t, err)
	require.Len(t, paths, 1)

	key := sqlcgen.GetRunArtifactParams{RunID: paths[0].RunID, ID: paths[0].ID}
	metadata, err := q.GetRunArtifact(t.Context(), key)
	require.NoError(t, err)

	return metadata, key
}

func usedStorage(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()

	var used int64

	err := pool.QueryRow(t.Context(), "select used_bytes from storage_usage where id = 1").
		Scan(&used)
	require.NoError(t, err)

	return used
}

func testFile(name string) pipeline.Artifact {
	return pipeline.Artifact{
		Format:      layout.FormatText,
		Name:        name,
		ContentType: "text/plain",
		Bytes:       []byte("test"),
		NodeID:      "report",
		RunID:       uuid.Nil,
	}
}

func TestPostgresDuplicateArtifactIDPreservesPublishedFile(t *testing.T) {
	s, pool := newTestStore(t, 100)
	ctx := t.Context()
	runID := uuid.New()
	file := testFile("report.txt")

	file.ID = uuid.New()

	expiry := time.Now().Add(time.Hour)
	require.NoError(t, s.Publish(ctx, runID, []pipeline.Artifact{file}, expiry))

	original := append([]byte(nil), file.Bytes...)

	file.Bytes = []byte("replacement")
	require.Error(t, s.Publish(ctx, runID, []pipeline.Artifact{file}, expiry))

	onDisk, err := os.ReadFile(
		filepath.Join(s.path, artifactDir, runID.String(), file.ID.String()),
	)
	require.NoError(t, err)
	require.Equal(t, original, onDisk)
	require.EqualValues(t, len(original), usedStorage(t, pool))
}
