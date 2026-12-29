package exploration

import (
	"context"
	"testing"
	"testing/synctest"

	"prism/internal/auth"
	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestExecuteTable(t *testing.T) {
	t.Parallel()

	m := newSessions(t)
	ctx := t.Context()
	owner := uuid.New()
	id, err := m.Create(ctx, owner)
	require.NoError(t, err)

	second, err := m.Create(ctx, owner)
	require.NoError(t, err)

	source := &table.Table{
		Columns: []table.Column{{Name: "n", Type: table.Integer}},
		Rows:    [][]any{{int64(1)}, {nil}},
	}
	read := func(_ context.Context, rows int64) (*table.Table, error) {
		require.Equal(t, int64(2), rows)

		return source, nil
	}

	_, _, err = m.Execute(ctx, uuid.New(), id, nil)
	require.ErrorIs(t, err, ErrNotFound)

	name, data, err := m.Execute(ctx, owner, id, read)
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

	_, _, err = m.Execute(
		ctx,
		owner,
		id,
		func(context.Context, int64) (*table.Table, error) {
			return &table.Table{
				Columns: source.Columns,
				Rows:    [][]any{{int64(1)}, {}},
			}, nil
		},
	)
	require.Error(t, err)

	limits, err := m.limits(ctx, owner)
	require.NoError(t, err)

	m.limits = func(context.Context, uuid.UUID) (auth.EffectiveLimits, error) {
		return limits, nil
	}
	limits.Rows = 1
	_, _, err = m.Execute(
		ctx,
		owner,
		id,
		func(_ context.Context, rows int64) (*table.Table, error) {
			require.Equal(t, int64(1), rows)

			return source, nil
		},
	)
	require.ErrorIs(t, err, ErrLimit)

	limits.Rows = 2

	next, _, err := m.Execute(ctx, owner, id, read)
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
		id, err := m.Create(ctx, owner)
		require.NoError(t, err)

		second, err := m.Create(ctx, owner)
		require.NoError(t, err)

		foreign, err := m.Create(ctx, other)
		require.NoError(t, err)

		wait := func(ctx context.Context, _ int64) (*table.Table, error) {
			<-ctx.Done()

			return nil, ctx.Err()
		}
		active, cancel := context.WithCancel(ctx)

		defer cancel()

		done := make(chan error, 1)

		go func() {
			_, _, execErr := m.Execute(active, owner, id, wait)
			done <- execErr
		}()

		synctest.Wait()

		_, _, err = m.Execute(ctx, owner, second, nil)
		require.ErrorIs(t, err, ErrLimit)

		_, _, err = m.Execute(
			ctx,
			other,
			foreign,
			func(context.Context, int64) (*table.Table, error) {
				return nil, context.Canceled
			},
		)
		require.ErrorIs(t, err, context.Canceled)

		cancel()
		require.ErrorIs(t, <-done, context.Canceled)

		_, _, err = m.Execute(ctx, owner, second, wait)
		require.ErrorIs(t, err, context.DeadlineExceeded)

		require.NoError(t, m.Use(owner, id, func(*duck.Session, string) error {
			_, _, execErr := m.Execute(ctx, owner, id, nil)
			require.ErrorIs(t, execErr, context.DeadlineExceeded)

			return nil
		}))
	})
}
