package postgres

import (
	"context"
	"sync"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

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

	request := func(revision int64, host string) collector.SourceRequest {
		return collector.SourceRequest{
			Connection: connection.Entry{
				Kind:     connection.Postgres,
				Name:     name,
				Revision: revision,
				Config: Config{
					DSN: secret.String(
						"postgres://reader@" + host + "/reports",
					),
				},
			},
			Query: "select value",
		}
	}
	c := New()

	defer c.Close()

	oldPool := newTrackedPool(t)

	oldPool.beginStarted = make(chan struct{})
	oldPool.beginAllowed = make(chan struct{})

	release := sync.OnceFunc(func() { close(oldPool.beginAllowed) })
	defer release()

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
		data *table.Table
		err  error
	}

	oldResult := make(chan result, 1)
	go func() {
		data, queryErr := c.FetchSource(ctx, request(1, "previous.example"))
		oldResult <- result{data, queryErr}
	}()

	select {
	case <-oldPool.beginStarted:
	case <-ctx.Done():
		t.Fatal("old query never reached BeginTx")
	}

	current, err := c.FetchSource(ctx, request(2, "current.example"))
	require.NoError(t, err)
	require.Equal(t, [][]any{{"current"}}, current.Rows)
	require.Never(t, func() bool {
		select {
		case <-oldPool.closed:
			return true
		default:
			return false
		}
	}, 20*time.Millisecond, time.Millisecond)

	release()

	select {
	case got := <-oldResult:
		require.NoError(t, got.err)
		require.Equal(t, [][]any{{"previous"}}, got.data.Rows)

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

func TestFetchSourceReleasesPoolForEachRequest(t *testing.T) {
	c := New()
	defer c.Close()

	req := sourceRequest("select value")
	for range 2 {
		pool := newTrackedPool(t)

		c.openPool = func(_ context.Context, cfg *pgxpool.Config) (queryPool, error) {
			require.Equal(t, "localhost", cfg.ConnConfig.Host)

			return pool, nil
		}

		prepareQuery(pool, "same")

		_, err := c.FetchSource(t.Context(), req)
		require.NoError(t, err)

		select {
		case <-pool.closed:
		case <-time.After(5 * time.Second):
			t.Fatal("snapshot pool did not close after query")
		}
	}

	c.Close()

	_, err := c.FetchSource(t.Context(), req)
	require.ErrorContains(t, err, "collector is closed")
}
