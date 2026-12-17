package postgres

import (
	"context"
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

// TestPoolConfig проверяет значения подключения и режим чтения PostgreSQL.
func TestPoolConfig(t *testing.T) {
	f := false
	dsn := secret.String(
		"postgres://u:p@localhost:5432/db",
	)

	pc, err := poolConfig(Config{DSN: dsn})
	require.NoError(t, err)
	require.Equal(
		t,
		"on",
		pc.ConnConfig.RuntimeParams["default_transaction_read_only"],
	)
	require.EqualValues(t, 4, pc.MaxConns)

	pc, err = poolConfig(Config{DSN: dsn, ReadOnly: &f, MaxConns: 7})
	require.NoError(t, err)
	require.NotContains(
		t,
		pc.ConnConfig.RuntimeParams,
		"default_transaction_read_only",
	)
	require.EqualValues(t, 7, pc.MaxConns)

	require.Equal(t, 30*time.Second, withDefaults(Config{}).StatementTimeout)

	_, err = poolConfig(Config{DSN: "://bad"})
	require.Error(t, err)
}

func TestPoolConfigDoesNotExposeDSN(t *testing.T) {
	const password = "test-postgres-parse-password"

	dsn := secret.String("postgres://reader:" + password + "@localhost:bad/db")
	_, err := poolConfig(Config{DSN: dsn})
	require.ErrorContains(t, err, "parse dsn")
	require.NotContains(t, err.Error(), dsn.Value())
	require.NotContains(t, err.Error(), password)
}

func TestPoolConfigRegistersKeywordPassword(t *testing.T) {
	const password = "test-postgres-keyword-password"

	_, err := poolConfig(
		Config{
			DSN: "host=localhost user=reader dbname=reports password=" + password,
		},
	)
	require.NoError(t, err)
	require.Equal(t, "***", secret.Redact(password))
}

// newMocked создаёт сборщик с тестовым пулом PostgreSQL.
func newMocked(t *testing.T) (*Collector, pgxmock.PgxPoolIface) {
	t.Helper()

	m, err := pgxmock.NewPool()
	require.NoError(t, err)

	c := New()

	c.openPool = func(context.Context, *pgxpool.Config) (queryPool, error) {
		return m, nil
	}

	t.Cleanup(c.Close)

	return c, m
}

func sourceRequest(sql string) collector.SourceRequest {
	return collector.SourceRequest{
		Connection: connection.Entry{
			Kind: connection.Postgres, Name: "main",
			Config: Config{DSN: "postgres://reader@localhost/main"},
		},
		Query: sql,
	}
}

// TestFetchSourceNamedArgs проверяет выполнение SQL-запроса и чтение строк.
func TestFetchSourceNamedArgs(t *testing.T) {
	c, m := newMocked(t)
	ts := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)

	m.ExpectBeginTx(pgx.TxOptions{AccessMode: pgx.ReadOnly})
	m.ExpectExec(`SET LOCAL statement_timeout = 30000`).
		WillReturnResult(pgxmock.NewResult("SET", 0))
	m.ExpectQuery(`select`).WithArgs(pgx.NamedArgs{"a": "1"}).
		WillReturnRows(pgxmock.NewRows([]string{"n", "t"}).AddRow(int64(5), ts))
	m.ExpectRollback()

	req := sourceRequest("select @a")

	req.Params = map[string]string{"a": "1"}

	got, err := c.FetchSource(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "n", Type: table.Integer}, {Name: "t", Type: table.DateTime},
	}, got.Columns)
	require.Equal(t, [][]any{{int64(5), ts}}, got.Rows)
	require.NoError(
		t,
		m.ExpectationsWereMet(),
	) // Commit не ожидался, значит и не вызывался
}

// TestFetchSourceEmpty проверяет пустой результат SQL-запроса.
func TestFetchSourceEmpty(t *testing.T) {
	c, m := newMocked(t)

	m.ExpectBeginTx(pgx.TxOptions{AccessMode: pgx.ReadOnly})
	m.ExpectExec(`SET LOCAL`).WillReturnResult(pgxmock.NewResult("SET", 0))
	m.ExpectQuery(`select`).
		WithArgs(pgx.NamedArgs{}).
		WillReturnRows(pgxmock.NewRows([]string{"n"}))
	m.ExpectRollback()

	got, err := c.FetchSource(
		t.Context(),
		sourceRequest("select 1 where false"),
	)
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{{Name: "n", Type: table.String}},
		got.Columns,
	)
	require.Empty(t, got.Rows)
	require.NoError(t, m.ExpectationsWereMet())
}

// TestFetchSourceQueryError проверяет передачу ошибки SQL-запроса.
func TestFetchSourceQueryError(t *testing.T) {
	c, m := newMocked(t)

	m.ExpectBeginTx(pgx.TxOptions{AccessMode: pgx.ReadOnly})
	m.ExpectExec(`SET LOCAL`).WillReturnResult(pgxmock.NewResult("SET", 0))
	m.ExpectQuery(`select`).
		WithArgs(pgx.NamedArgs{}).
		WillReturnError(context.DeadlineExceeded)
	m.ExpectRollback()

	_, err := c.FetchSource(t.Context(), sourceRequest("select 1"))
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, m.ExpectationsWereMet())
}

// TestFetchSourceUnknownDB проверяет отказ для неизвестной базы данных.
func TestFetchSourceUnknownDB(t *testing.T) {
	c, _ := newMocked(t)

	_, err := c.FetchSource(t.Context(), collector.SourceRequest{
		Connection: connection.Entry{Kind: connection.Postgres, Name: "nope"},
		Query:      "select 1",
	})
	require.EqualError(t, err, `postgres connection "nope" is unavailable`)
}

func TestFetchSource(t *testing.T) {
	c, m := newMocked(t)
	m.ExpectBeginTx(pgx.TxOptions{AccessMode: pgx.ReadOnly})
	m.ExpectExec(`SET LOCAL statement_timeout = 30000`).
		WillReturnResult(pgxmock.NewResult("SET", 0))
	m.ExpectQuery(`select`).WithArgs(pgx.NamedArgs{}).
		WillReturnRows(pgxmock.NewRows([]string{"z", "a"}).AddRow(int32(1), true))
	m.ExpectRollback()

	got, err := c.FetchSource(
		t.Context(),
		sourceRequest("select 1 as z, true as a"),
	)
	require.NoError(t, err)
	require.Equal(
		t,
		[]table.Column{
			{Name: "z", Type: table.Integer},
			{Name: "a", Type: table.Boolean},
		},
		got.Columns,
	)
	require.Equal(t, [][]any{{int64(1), true}}, got.Rows)
	require.NoError(t, m.ExpectationsWereMet())
}
