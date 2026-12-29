package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/export/table"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// TestIntegrationReadOnly проверяет выполнение запросов в режиме чтения на тестовой PostgreSQL.
func TestIntegrationReadOnly(t *testing.T) {
	dsn := os.Getenv("PRISM_PG_COLLECTOR_TEST_DSN")
	if dsn == "" {
		t.Skip("PRISM_PG_COLLECTOR_TEST_DSN is not set")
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

func TestIntegrationCompletion(t *testing.T) {
	dsn := os.Getenv("PRISM_PG_COLLECTOR_TEST_DSN")
	if dsn == "" {
		t.Skip("PRISM_PG_COLLECTOR_TEST_DSN is not set")
	}

	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)

	defer admin.Close(ctx)

	exec := func(sql string) {
		t.Helper()

		_, err := admin.Exec(ctx, sql)
		require.NoError(t, err)
	}
	exec(`CREATE ROLE pgcoll_reader; CREATE SCHEMA pgcoll_sales;
 CREATE TABLE pgcoll_sales.orders(id int, hidden text);
 CREATE TABLE pgcoll_sales.private(id int);
 GRANT SELECT(id) ON pgcoll_sales.orders TO pgcoll_reader;`)

	defer exec("DROP SCHEMA pgcoll_sales CASCADE; DROP ROLE pgcoll_reader")

	options := " options='-c role=pgcoll_reader'"
	if strings.HasPrefix(dsn, "postgres://") ||
		strings.HasPrefix(dsn, "postgresql://") {
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}

		options = sep + "options=-c%20role%3Dpgcoll_reader"
	}

	reader := connection.Entry{
		Kind:   connection.Postgres,
		Name:   "reader",
		Config: Config{DSN: secret.String(dsn + options)},
	}
	owner := connection.Entry{
		Kind:   connection.Postgres,
		Name:   "owner",
		Config: Config{DSN: secret.String(dsn)},
	}
	labels := func(t *testing.T, entry connection.Entry, sql string) []string {
		t.Helper()

		got, err := Complete(ctx, entry, sql, len(sql))
		require.NoError(t, err)
		require.NotNil(t, got.Items)

		names := make([]string, 0, len(got.Items))
		for _, item := range got.Items {
			names = append(names, item.Label)
		}

		return names
	}

	const (
		from    = "SELECT * FROM pgcoll_sales."
		columns = from + "orders AS o WHERE o."
	)

	require.Empty(t, labels(t, reader, columns))
	require.Empty(t, salesObjects(t, reader))
	exec("GRANT USAGE ON SCHEMA pgcoll_sales TO pgcoll_reader")
	require.ElementsMatch(
		t,
		[]string{"pgcoll_sales", "pgcoll_sales.orders"},
		labels(t, reader, "SELECT * FROM pgcoll_"),
	)
	require.Equal(t, []string{"orders"}, labels(t, reader, from))
	t.Run("separate connections", func(t *testing.T) {
		t.Run("reader", func(t *testing.T) {
			t.Parallel()
			require.Equal(t, []string{"id"}, labels(t, reader, columns))
		})
		t.Run("owner", func(t *testing.T) {
			t.Parallel()
			require.ElementsMatch(
				t,
				[]string{"hidden", "id"},
				labels(t, owner, columns),
			)
		})
	})
	require.Equal(
		t,
		[]string{"id"},
		labels(t, reader, "SELECT pg_sleep(10); "+columns),
	)
	exec("REVOKE SELECT(id) ON pgcoll_sales.orders FROM pgcoll_reader")
	require.Empty(t, labels(t, reader, columns))
	require.Empty(t, labels(t, reader, from))
	require.Empty(t, salesObjects(t, reader))

	exec(`ALTER TABLE pgcoll_sales.orders ADD COLUMN amount numeric(8,2);
 COMMENT ON TABLE pgcoll_sales.orders IS 'Orders';
 COMMENT ON COLUMN pgcoll_sales.orders.amount IS 'Total';
 COMMENT ON COLUMN pgcoll_sales.orders.hidden IS 'Secret';
 CREATE VIEW pgcoll_sales.orders_view AS SELECT id FROM pgcoll_sales.orders;
 CREATE MATERIALIZED VIEW pgcoll_sales.totals AS SELECT id FROM pgcoll_sales.orders;
 GRANT SELECT(id,amount) ON pgcoll_sales.orders TO pgcoll_reader;
 GRANT SELECT ON pgcoll_sales.orders_view, pgcoll_sales.totals TO pgcoll_reader;`)
	require.Equal(t, []CatalogObject{
		{
			Schema:      "pgcoll_sales",
			Name:        "orders",
			Kind:        "table",
			Description: "Orders",
			Columns: []CatalogColumn{
				{
					Name: "id",
					Type: "integer",
				},
				{Name: "amount", Type: "numeric(8,2)", Description: "Total"},
			},
		},
		{
			Schema:  "pgcoll_sales",
			Name:    "orders_view",
			Kind:    "view",
			Columns: []CatalogColumn{{Name: "id", Type: "integer"}},
		},
		{
			Schema:  "pgcoll_sales",
			Name:    "totals",
			Kind:    "materialized_view",
			Columns: []CatalogColumn{{Name: "id", Type: "integer"}},
		},
	}, salesObjects(t, reader))
}

func salesObjects(t *testing.T, entry connection.Entry) []CatalogObject {
	t.Helper()

	catalog, err := ReadCatalog(t.Context(), entry)
	require.NoError(t, err)
	require.NotEmpty(t, catalog.Database)

	var sales []CatalogObject

	for _, obj := range catalog.Objects {
		if obj.Schema == "pgcoll_sales" {
			sales = append(sales, obj)
		}
	}

	return sales
}
