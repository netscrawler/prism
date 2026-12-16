package duck

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"
	"time"

	"support_bot/internal/export/table"

	duckdb "github.com/duckdb/duckdb-go/v2"
	"github.com/stretchr/testify/require"
)

const (
	// The volatile probe cancels during execution. The aggregate needs constant
	// memory and still finishes if the driver fails to interrupt it.
	cancellableAggregate = `
		with probe as materialized (select cancel_active_query() as seed)
		select sum(sin(i::double) + seed) from probe, range(120000000) as r(i)
	`
)

type queryCancellationProbe struct {
	typ   duckdb.TypeInfo
	start func()
}

func (p *queryCancellationProbe) Config() duckdb.ScalarFuncConfig {
	return duckdb.ScalarFuncConfig{ResultTypeInfo: p.typ, Volatile: true}
}

func (p *queryCancellationProbe) Executor() duckdb.ScalarFuncExecutor {
	return duckdb.ScalarFuncExecutor{
		RowExecutor: func([]driver.Value) (any, error) {
			p.start()

			return int64(0), nil
		},
	}
}

func TestDuckDBQueryContextInterruptsActiveQuery(t *testing.T) {
	db, err := sql.Open("duckdb", "?threads=1")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	conn, err := db.Conn(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close()) })

	ctx, cancelledAt := cancelActiveQuery(t, conn)
	rows, err := conn.QueryContext(ctx, cancellableAggregate)

	if rows != nil {
		defer func() { require.NoError(t, rows.Close()) }()

		t.Fatalf(
			"QueryContext returned rows instead of an interrupt: %v",
			rows.Err(),
		)
	}

	var dbErr *duckdb.Error

	require.ErrorAs(t, err, &dbErr)
	require.Equal(t, duckdb.ErrorTypeInterrupt, dbErr.Type)
	require.Len(t, cancelledAt, 1)
	require.Less(t, time.Since(<-cancelledAt), time.Second)

	var one int

	require.NoError(t, conn.QueryRowContext(t.Context(), "select 1").Scan(&one))
	require.Equal(t, 1, one)
}

func TestSessionInterruptsMaterializationAndReleasesTransaction(t *testing.T) {
	session, err := NewSession(t.Context(), t.TempDir(), Config{Threads: 1})
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, session.Close())

		_, queryErr := session.Materialize(
			context.WithoutCancel(t.Context()),
			"after_close",
			"select 1",
		)
		require.ErrorIs(t, queryErr, sql.ErrConnDone)
	})
	require.NoError(t, session.Register(t.Context(), "source", &table.Table{
		Columns: []table.Column{{Name: "value", Type: table.Integer}},
		Rows:    [][]any{{int64(1)}},
	}))

	ctx, cancelledAt := cancelActiveQuery(t, session.conn)
	views := map[string]string{"input": "source"}
	got, err := session.MaterializeWithViews(
		ctx,
		"result",
		cancellableAggregate,
		views,
	)

	var dbErr *duckdb.Error

	require.Nil(t, got)
	require.ErrorAs(t, err, &dbErr)
	require.Equal(t, duckdb.ErrorTypeInterrupt, dbErr.Type)
	require.Len(t, cancelledAt, 1)
	require.Less(t, time.Since(<-cancelledAt), time.Second)

	got, err = session.MaterializeWithViews(
		t.Context(), "result", "select value from input", views,
	)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, got.Rows)
}

func cancelActiveQuery(
	t *testing.T,
	conn *sql.Conn,
) (context.Context, <-chan time.Time) {
	t.Helper()

	typ, err := duckdb.NewTypeInfo(duckdb.TYPE_BIGINT)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)

	cancelledAt := make(chan time.Time, 1)
	require.NoError(
		t,
		duckdb.RegisterScalarUDF(
			conn,
			"cancel_active_query",
			&queryCancellationProbe{
				typ: typ,
				start: func() {
					select {
					case cancelledAt <- time.Now():
						cancel()
					default:
					}
				},
			},
		),
	)

	return ctx, cancelledAt
}
