package exploration

import (
	"os"
	"testing"

	"prism/internal/connection"
	"prism/internal/pkg/secret"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

func TestSQLParameters(t *testing.T) {
	t.Parallel()

	req := SQLRequest{
		SQL:    `select $$a@example.com$$, '@hello', "@col", /* @skip */ @from::text, n=@n or x=@n;`,
		Params: map[string]string{"from": "x", "n": "1"},
	}
	query, values, err := req.bindPostgres()
	require.NoError(t, err)
	require.Equal(
		t,
		`select $$a@example.com$$, '@hello', "@col", /* @skip */ $1::text, n=$2 or x=$2`,
		query,
	)
	require.Equal(t, []any{"x", "1"}, values)
}

func TestSQLPostgresRead(t *testing.T) {
	t.Parallel()

	for _, query := range []string{
		"delete from t",
		"select 1; select 2",
		"select 1 into t",
		"select * from t for update",
		"explain analyze delete from t",
		"with x as (delete from t returning *) select * from x",
		"explain analyze with x as (delete from t returning *) select * from x",
		"explain with x as (update t set i=2 returning *) select * from x",
		"select pg_catalog.set_config('a','b',true)",
		"select nextval('x')",
		"select pg_read_file('test')",
		"select @missing",
		"select $1",
	} {
		_, _, err := (SQLRequest{SQL: query}).postgres(
			t.Context(),
			connection.Entry{},
			2,
		)
		require.ErrorIs(t, err, ErrInvalidSQL, query)
	}

	dsn := os.Getenv("PRISM_TEST_DATABASE_URL")
	if dsn == "" {
		return
	}

	entry := connection.Entry{
		Kind:   connection.Postgres,
		Name:   "test",
		Config: connection.PostgresConfig{DSN: secret.String(dsn)},
	}
	req := SQLRequest{
		SQL:    `select 1, 2, $$a@example.com$$, @v::text as id, 3.25::numeric as id, 4 as "ID"`,
		Params: map[string]string{"v": "value"},
	}
	result, _, readErr := req.postgres(t.Context(), entry, 2)
	require.NoError(t, readErr)
	require.Equal(
		t,
		[]any{int64(1), int64(2), "a@example.com", "value", 3.25, int64(4)},
		result.Rows[0],
	)

	for i, name := range []string{"?column?", "?column?_2", "?column?_3", "id", "id_2", "ID_3"} {
		require.Equal(t, name, result.Columns[i].Name)
	}

	probe := SQLRequest{
		SQL: "SELECT CASE WHEN i = 4 THEN 1e500::numeric ELSE 1 END AS n FROM generate_series(1,4) AS s(i) ORDER BY i",
	}
	got, truncated, err := probe.postgres(t.Context(), entry, 3)
	require.NoError(t, err)
	require.True(t, truncated)
	require.Equal(
		t,
		[][]any{{float64(1)}, {float64(1)}, {float64(1)}},
		got.Rows,
	)

	_, _, err = probe.postgres(t.Context(), entry, 4)
	require.Error(t, err)

	for _, prefix := range []string{
		"",
		"explain ",
		"explain analyze ",
	} {
		req := SQLRequest{
			SQL:    prefix + "with t as (select generate_series(1,5) as i) select @v::text as msg, i from t; -- end",
			Params: map[string]string{"v": "'; delete from t"},
		}
		got, _, err := req.postgres(t.Context(), entry, 2)
		require.NoError(t, err)
		require.NotEmpty(t, got.Rows)
		require.LessOrEqual(t, len(got.Rows), 2)

		if prefix == "" {
			require.Len(t, got.Rows, 2)
			require.Equal(t, req.Params["v"], got.Rows[0][0])
		}
	}
}

func TestSQLDuckDB(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	db, openErr := duck.NewSession(ctx, t.TempDir(), duck.Config{Threads: 1})
	require.NoError(t, openErr)

	defer db.Close()

	require.NoError(t, db.Exec(ctx, "SET lock_configuration = true"))

	req := SQLRequest{Params: map[string]string{"v": "'; delete from t"}}
	for _, q := range []string{
		"create temporary table t as select i, $v as msg from range(5) t(i)",
		"insert into t values(10, 'a')",
		"delete from t where i = 10",
		"update t set i=i+1",
		"explain select * from t",
		"explain analyze select * from t",
		"select $v as s; -- end",
	} {
		req.SQL = q

		got, _, err := req.local(ctx, db, 2)
		require.NoError(t, err, q)
		require.NotEmpty(t, got.Rows, q)
	}

	for _, q := range []string{
		"select 1; select 2",
		"delete from t; select 1",
		"set threads=2",
		"create table y(i integer)",
		"attach 'test.db'",
		"select * from read_csv('/etc/hosts')",
		"explain analyze update t set i=0",
		"explain analyze with c as (delete from t returning *) select * from c",
		"explain with c as (delete from t returning *) select * from c",
		"copy t to 'file.csv'",
		"drop table t",
		"select $missing",
	} {
		req.SQL = q

		_, _, err := req.local(ctx, db, 2)
		require.ErrorIs(t, err, ErrInvalidSQL, q)
	}

	req.SQL = "/* ; */ select * from t order by i; -- ;"

	got, _, err := req.local(ctx, db, 2)
	require.NoError(t, err)
	require.Len(t, got.Rows, 2)
	require.Equal(t, []any{int64(1), req.Params["v"]}, got.Rows[0])
}

func TestDuckDBProbe(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	db, err := duck.NewSession(ctx, t.TempDir(), duck.Config{Threads: 1})
	require.NoError(t, err)

	defer db.Close()

	for _, query := range []string{
		"SELECT CASE WHEN i = 3 THEN INTERVAL '500 years' ELSE INTERVAL '1 day' END AS d FROM range(4) AS t(i) ORDER BY i",
		"SELECT CASE WHEN i = 3 THEN 18446744073709551615::UBIGINT ELSE 1::UBIGINT END AS n FROM range(4) AS t(i) ORDER BY i",
	} {
		got, truncated, err := (SQLRequest{SQL: query}).local(ctx, db, 3)
		require.NoError(t, err)
		require.True(t, truncated)
		require.Len(t, got.Rows, 3)

		_, _, err = (SQLRequest{SQL: query}).local(ctx, db, 4)
		require.Error(t, err)
	}
}
