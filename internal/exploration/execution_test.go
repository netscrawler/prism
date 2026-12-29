package exploration

import (
	"context"
	"testing"
	"testing/synctest"

	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/processor/duck"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestExecuteTable(t *testing.T) {
	t.Parallel()

	m := newSessions(t)
	ctx := t.Context()
	owner := uuid.New()
	limits, err := m.limits(ctx, owner)
	require.NoError(t, err)

	id, err := m.Create(ctx, owner)
	require.NoError(t, err)

	second, err := m.Create(ctx, owner)
	require.NoError(t, err)

	source := &table.Table{
		Columns: []table.Column{{Name: "n", Type: table.Integer}},
		Rows:    [][]any{{int64(1)}, {nil}},
	}
	read := func(_ context.Context, _ *session, rows int64) (*table.Table, dependencies, error) {
		require.Equal(t, int64(2), rows)

		return source, dependencies{}, nil
	}

	_, _, err = m.execute(ctx, uuid.New(), id, limits, nil)
	require.ErrorIs(t, err, ErrNotFound)

	name, data, err := m.execute(ctx, owner, id, limits, read)
	require.NoError(t, err)
	require.Equal(t, source, data)
	require.NoError(t, m.Use(owner, id, func(db *duck.Session, _ string) error {
		return db.Exec(ctx, "UPDATE "+name+" SET n=42 WHERE n=1")
	}))
	require.NoError(
		t,
		m.Use(owner, second, func(db *duck.Session, _ string) error {
			require.Error(t, db.Exec(ctx, "SELECT * FROM "+name))

			return nil
		}),
	)

	_, _, err = m.execute(
		ctx,
		owner,
		id,
		limits,
		func(context.Context, *session, int64) (*table.Table, dependencies, error) {
			return &table.Table{
				Columns: source.Columns,
				Rows:    [][]any{{int64(1)}, {}},
			}, dependencies{connections: []pgtype.UUID{pgID(uuid.New())}}, nil
		},
	)
	require.Error(t, err)

	require.NoError(t, m.use(ctx, owner, id, 0, func(s *session) error {
		require.Empty(t, s.sources)

		return nil
	}))

	limits.Rows = 1
	_, _, err = m.execute(
		ctx,
		owner,
		id,
		limits,
		func(_ context.Context, _ *session, rows int64) (*table.Table, dependencies, error) {
			require.Equal(t, int64(1), rows)

			return source, dependencies{}, nil
		},
	)
	require.ErrorIs(t, err, ErrLimit)

	limits.Rows = 2

	next, _, err := m.execute(ctx, owner, id, limits, read)
	require.NoError(t, err)
	require.NotEqual(t, name, next)
	require.NoError(t, m.Use(owner, id, func(db *duck.Session, _ string) error {
		got, queryErr := db.Materialize(
			ctx,
			"check_data",
			"SELECT * FROM "+name+" UNION ALL SELECT * FROM "+next,
		)
		require.NoError(t, queryErr)
		require.Equal(
			t,
			[][]any{{int64(42)}, {nil}, {int64(1)}, {nil}},
			got.Rows,
		)

		return nil
	}))
}

func TestExecuteLimits(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := newSessions(t)
		ctx := t.Context()
		owner, other := uuid.New(), uuid.New()
		limits, err := m.limits(ctx, owner)
		require.NoError(t, err)

		id, err := m.Create(ctx, owner)
		require.NoError(t, err)

		second, err := m.Create(ctx, owner)
		require.NoError(t, err)

		foreign, err := m.Create(ctx, other)
		require.NoError(t, err)

		wait := func(ctx context.Context, _ *session, _ int64) (*table.Table, dependencies, error) {
			<-ctx.Done()

			return nil, dependencies{}, ctx.Err()
		}
		active, cancel := context.WithCancel(ctx)

		defer cancel()

		done := make(chan error, 1)

		go func() {
			_, _, execErr := m.execute(active, owner, id, limits, wait)
			done <- execErr
		}()

		synctest.Wait()

		_, _, err = m.execute(ctx, owner, second, limits, nil)
		require.ErrorIs(t, err, ErrLimit)

		_, _, err = m.execute(
			ctx,
			other,
			foreign,
			limits,
			func(context.Context, *session, int64) (*table.Table, dependencies, error) {
				return nil, dependencies{}, context.Canceled
			},
		)
		require.ErrorIs(t, err, context.Canceled)

		cancel()
		require.ErrorIs(t, <-done, context.Canceled)

		_, _, err = m.execute(ctx, owner, second, limits, wait)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		require.NoError(t, m.Use(owner, id, func(*duck.Session, string) error {
			_, _, execErr := m.execute(ctx, owner, id, limits, nil)
			require.ErrorIs(t, execErr, context.DeadlineExceeded)

			return nil
		}))
	})
}

func TestMissingDashboardDependency(t *testing.T) {
	t.Parallel()

	req := SQLRequest{
		Kind:        "dashboard",
		DashboardID: new(uuid.New()),
		Version:     new(1),
	}
	for _, p := range []*service.DashboardPublication{nil, {ID: *req.DashboardID, Version: 2}, {ID: uuid.New(), Version: 1}} {
		_, err := req.dependencies(TableData{Dashboard: p})
		require.ErrorIs(t, err, models.ErrNotFound)
	}
}
