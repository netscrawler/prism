package exploration

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"prism/internal/auth"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func newSessions(t *testing.T) *Sessions {
	t.Helper()

	m := NewSessions(
		func(context.Context, uuid.UUID) (auth.EffectiveLimits, error) {
			return auth.EffectiveLimits{
				Sessions:        2,
				ParallelQueries: 1,
				QuerySeconds:    2,
				Rows:            2,
				MemoryBytes:     64 << 20,
				TempBytes:       128 << 20,
			}, nil
		},
		time.Minute,
		slog.New(slog.DiscardHandler),
	)
	t.Cleanup(func() { require.NoError(t, m.Close()) })

	return m
}

func TestSessionIsolation(t *testing.T) {
	t.Parallel()

	m := newSessions(t)
	ctx := t.Context()
	owner, other := uuid.New(), uuid.New()

	var (
		ids   [2]uuid.UUID
		files [2]string
	)

	for i := range ids {
		req, cancel := context.WithCancel(ctx)
		id, err := m.Create(req, owner)

		cancel()
		require.NoError(t, err)

		ids[i] = id
		require.NoError(
			t,
			m.Use(owner, id, func(db *duck.Session, dir string) error {
				files[i] = filepath.Join(dir, "input")
				require.NoError(
					t,
					os.WriteFile(files[i], []byte{byte(i)}, 0o600),
				)

				return db.Exec(
					ctx,
					"CREATE TEMP TABLE data AS SELECT 1 AS value",
				)
			}),
		)
	}

	require.ErrorIs(t, m.Resume(other, ids[0]), ErrNotFound)
	require.ErrorIs(t, m.End(other, ids[0]), ErrNotFound)
	require.NoError(t, m.Resume(owner, ids[0]))
	require.NoError(
		t,
		m.Use(owner, ids[0], func(db *duck.Session, _ string) error {
			require.Error(t, db.Exec(ctx, "SET memory_limit='1GB'"))
			require.ErrorContains(
				t,
				db.Exec(ctx, "COPY data TO '/invalid/external.csv'"),
				"disabled",
			)

			return db.Exec(ctx, "UPDATE data SET value=2")
		}),
	)

	for i, id := range ids {
		require.NoError(
			t,
			m.Use(owner, id, func(db *duck.Session, dir string) error {
				data, err := os.ReadFile(filepath.Join(dir, "input"))
				require.NoError(t, err)
				require.Equal(t, []byte{byte(i)}, data)

				result, err := db.Materialize(
					ctx,
					"saved",
					`SELECT value, current_setting('memory_limit') AS mem,
                current_setting('max_temp_directory_size') AS disk,
                current_setting('enable_external_access') AS access_enabled FROM data`,
				)
				require.NoError(t, err)
				require.Equal(
					t,
					[][]any{{int64(2 - i), "64.0 MiB", "128.0 MiB", false}},
					result.Rows,
				)

				return nil
			}),
		)
		require.NoError(t, m.End(owner, id))
		require.NoDirExists(t, filepath.Dir(files[i]))
		require.ErrorIs(t, m.Resume(owner, id), ErrNotFound)
	}
}

func TestSessionExpiration(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := newSessions(t)
		owner := uuid.New()
		id, err := m.Create(t.Context(), owner)
		require.NoError(t, err)

		var path string

		require.NoError(
			t,
			m.Use(owner, id, func(_ *duck.Session, dir string) error {
				path = dir

				time.Sleep(2 * time.Minute)
				require.DirExists(t, path)

				return nil
			}),
		)
		time.Sleep(50 * time.Second)
		require.NoError(t, m.Resume(owner, id))
		time.Sleep(50 * time.Second)
		require.ErrorIs(t, m.Resume(uuid.New(), id), ErrNotFound)
		require.DirExists(t, path)
		time.Sleep(10 * time.Second)
		synctest.Wait()
		require.NoDirExists(t, path)
		require.ErrorIs(t, m.Resume(owner, id), ErrNotFound)
		require.ErrorIs(
			t,
			m.CheckExport(t.Context(), owner, id, History{}, nil),
			ErrNotFound,
		)
	})
}

func TestSessionAdmission(t *testing.T) {
	t.Parallel()

	m := newSessions(t)
	ctx := t.Context()
	owner := uuid.New()
	id, err := m.Create(ctx, owner)
	require.NoError(t, err)

	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, createErr := m.Create(ctx, owner)
			results <- createErr
		}()
	}

	require.ElementsMatch(
		t,
		[]error{nil, ErrLimit},
		[]error{<-results, <-results},
	)

	_, err = m.Create(ctx, uuid.New())
	require.NoError(t, err)
	require.NoError(t, m.End(owner, id))

	id, err = m.Create(ctx, owner)
	require.NoError(t, err)

	var path string

	require.NoError(
		t,
		m.Use(owner, id, func(_ *duck.Session, dir string) error {
			path = dir

			return nil
		}),
	)
	require.NoError(t, m.Close())
	require.NoDirExists(t, path)

	_, err = m.Create(ctx, owner)
	require.Error(t, err)
}

func TestSessionOpenErrors(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)

	m := newSessions(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := m.Create(ctx, uuid.New())
	require.ErrorIs(t, err, context.Canceled)

	failure := errors.New("limits unavailable")

	m.limits = func(context.Context, uuid.UUID) (auth.EffectiveLimits, error) {
		return auth.EffectiveLimits{}, failure
	}
	_, err = m.Create(t.Context(), uuid.New())
	require.ErrorIs(t, err, failure)

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestCloseWaitsForWork(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := newSessions(t)
		owner := uuid.New()
		id, err := m.Create(t.Context(), owner)
		require.NoError(t, err)

		done := make(chan error, 1)

		var path string

		err = m.Use(owner, id, func(db *duck.Session, dir string) error {
			path = dir

			go func() { done <- m.Close() }()

			synctest.Wait()
			require.Empty(t, done)
			require.DirExists(t, path)

			return db.Exec(t.Context(), "CREATE TEMP TABLE data AS SELECT 1")
		})
		require.NoError(t, err)
		require.NoError(t, <-done)
		require.NoDirExists(t, path)
	})
}
