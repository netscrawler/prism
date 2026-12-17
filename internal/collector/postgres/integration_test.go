package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/export/table"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// TestIntegrationReadOnly проверяет выполнение запросов в режиме чтения на тестовой PostgreSQL.
func TestIntegrationReadOnly(t *testing.T) {
	dsn := os.Getenv("PG_COLLECTOR_TEST_DSN")
	if dsn == "" {
		t.Skip("PG_COLLECTOR_TEST_DSN is not set")
	}

	ctx := context.Background()

	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)

	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "drop table if exists pgcoll_tmp")
		_ = admin.Close(ctx)
	})

	_, err = admin.Exec(
		ctx,
		"drop table if exists pgcoll_tmp; create table pgcoll_tmp(i int); insert into pgcoll_tmp values (1)",
	)
	require.NoError(t, err)

	c := New()
	t.Cleanup(c.Close)

	entry := connection.Entry{
		Kind: connection.Postgres, Name: "db",
		Config: Config{DSN: secret.String(dsn), StatementTimeout: time.Second},
	}
	req := collector.SourceRequest{Connection: entry}

	for _, query := range []string{
		"delete from pgcoll_tmp",
		"create table pgcoll_x(i int)",
		"select 1; delete from pgcoll_tmp",
	} {
		req.Query = query
		_, err = c.FetchSource(ctx, req)
		require.Error(t, err, query)
	}

	var n int

	require.NoError(
		t,
		admin.QueryRow(ctx, "select count(*) from pgcoll_tmp").Scan(&n),
	)
	require.Equal(t, 1, n)

	start := time.Now()

	req.Query = "select pg_sleep(5)"
	_, err = c.FetchSource(ctx, req)
	require.Error(t, err)
	require.Less(t, time.Since(start), 4*time.Second)

	req.Query = "show default_transaction_read_only"

	got, err := c.FetchSource(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "default_transaction_read_only", got.Columns[0].Name)
	require.Equal(t, [][]any{{"on"}}, got.Rows)

	req.Query = "select @v::text as v"
	req.Params = map[string]string{"v": "1; drop table x"}
	got, err = c.FetchSource(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "v", got.Columns[0].Name)
	require.Equal(t, [][]any{{"1; drop table x"}}, got.Rows)

	testIntegratedSource(t, c, entry)
}

func testIntegratedSource(t *testing.T, c *Collector, entry connection.Entry) {
	t.Helper()

	req := collector.SourceRequest{
		Connection: entry,
		Query:      "select 1 as b, 2.5::numeric as a, date '2026-01-02' as d, null::boolean as n",
	}
	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "b", Type: table.Integer},
		{Name: "a", Type: table.Number},
		{Name: "d", Type: table.Date},
		{Name: "n", Type: table.Boolean},
	}, got.Columns)
	require.Equal(
		t,
		[][]any{
			{
				int64(1),
				float64(2.5),
				time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
				nil,
			},
		},
		got.Rows,
	)
}
