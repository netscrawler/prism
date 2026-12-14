package postgres

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/connection"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

type testProvider func(context.Context, connection.Kind, string) (connection.Entry, error)

func (provider testProvider) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	return provider(ctx, kind, name)
}

type trackedPool struct {
	pgxmock.PgxPoolIface

	beginStarted chan struct{}
	beginAllowed chan struct{}
	closed       chan struct{}
}

func (pool *trackedPool) BeginTx(
	ctx context.Context,
	opts pgx.TxOptions,
) (pgx.Tx, error) {
	if pool.beginStarted != nil {
		close(pool.beginStarted)

		select {
		case <-pool.beginAllowed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	return pool.PgxPoolIface.BeginTx(ctx, opts)
}

func (pool *trackedPool) Close() {
	pool.PgxPoolIface.Close()
	close(pool.closed)
}

func TestCollectorSwitchesPoolWithoutInterruptingReservedQuery(t *testing.T) {
	t.Parallel()

	const name = "reports"

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	var rev atomic.Int64

	rev.Store(1)

	provider := testProvider(
		func(_ context.Context, kind connection.Kind, gotName string) (connection.Entry, error) {
			if kind != connection.Postgres || gotName != name {
				return connection.Entry{}, connection.ErrNotFound
			}

			revision := rev.Load()
			host := "previous.example"

			if revision == 2 {
				host = "current.example"
			}

			return connection.Entry{
				Revision: revision,
				Config: Config{
					DSN: secret.String(
						"postgres://reader@" + host + "/reports",
					),
				},
			}, nil
		},
	)

	c, err := NewWithProvider(ctx, provider, nil, slog.New(slog.DiscardHandler))
	require.NoError(t, err)

	defer c.Close()

	oldPool := newTrackedPool(t)

	oldPool.beginStarted = make(chan struct{})
	oldPool.beginAllowed = make(chan struct{})

	var release sync.Once

	defer release.Do(func() { close(oldPool.beginAllowed) })

	newPool := newTrackedPool(t)

	prepareQuery(oldPool, "previous")
	prepareQuery(newPool, "current")

	c.openPool = func(_ context.Context, cfg *pgxpool.Config) (queryPool, error) {
		if cfg.ConnConfig.Host == "previous.example" {
			return oldPool, nil
		}

		return newPool, nil
	}

	type result struct {
		rows []map[string]any
		err  error
	}

	oldResult := make(chan result, 1)
	go func() {
		rows, queryErr := c.Fetch(ctx, name, "select value", nil)
		oldResult <- result{rows, queryErr}
	}()

	select {
	case <-oldPool.beginStarted:
	case <-ctx.Done():
		t.Fatal("old query never reached BeginTx")
	}

	rev.Store(2)

	current, err := c.Fetch(ctx, name, "select value", nil)
	require.NoError(t, err)
	require.Equal(t, []map[string]any{{"value": "current"}}, current)
	require.Never(t, func() bool {
		select {
		case <-oldPool.closed:
			return true
		default:
			return false
		}
	}, 20*time.Millisecond, time.Millisecond)

	release.Do(func() { close(oldPool.beginAllowed) })

	select {
	case got := <-oldResult:
		require.NoError(t, got.err)
		require.Equal(t, []map[string]any{{"value": "previous"}}, got.rows)

	case <-ctx.Done():
		t.Fatal("old query did not finish")
	}

	select {
	case <-oldPool.closed:
	case <-ctx.Done():
		t.Fatal("old pool did not close")
	}

	c.Close()

	select {
	case <-newPool.closed:
	default:
		t.Fatal("active pool did not close")
	}
}

func newTrackedPool(t *testing.T) *trackedPool {
	t.Helper()

	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, mock.ExpectationsWereMet()) })

	return &trackedPool{PgxPoolIface: mock, closed: make(chan struct{})}
}

func prepareQuery(pool *trackedPool, value string) {
	pool.ExpectBeginTx(pgx.TxOptions{AccessMode: pgx.ReadOnly})
	pool.ExpectExec(`SET LOCAL statement_timeout = 30000`).
		WillReturnResult(pgxmock.NewResult("SET", 0))
	pool.ExpectQuery("select value").WithArgs(pgx.NamedArgs{}).
		WillReturnRows(pgxmock.NewRows([]string{"value"}).AddRow(value))
	pool.ExpectRollback()
	pool.ExpectClose()
}

func TestSnapshotLeasePreservesLivePool(t *testing.T) {
	live := newTrackedPool(t)
	previous := newTrackedPool(t)
	c := &Collector{
		dbs: map[string]*target{"reports": {pool: live, revision: 2}},
		openPool: func(_ context.Context, cfg *pgxpool.Config) (queryPool, error) {
			require.Equal(t, "previous.example", cfg.ConnConfig.Host)

			return previous, nil
		},
	}

	defer c.Close()

	lease, release, err := c.acquireSnapshot(t.Context(), connection.Entry{
		Name:     "reports",
		Kind:     connection.Postgres,
		Revision: 1,
		Config:   Config{DSN: "postgres://reader@previous.example/reports"},
	})
	require.NoError(t, err)
	release()

	require.Same(t, previous, lease.pool)
	require.Same(t, live, c.dbs["reports"].pool)
}
