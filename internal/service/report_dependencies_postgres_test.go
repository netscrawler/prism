package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportCreateLocksConnectionDependencies(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := localAccountContext(t, pool, auth.RoleEditor)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)

	defer cancel()

	owner, _ := auth.PrincipalFrom(localAccountContext(t, pool, auth.RoleAdmin))
	_, err := pool.Exec(ctx, `
		insert into connections(id, name, kind, properties, updated_by_login,updated_by_id) values
		  ($1, 'metrics', 'prometheus', '{"grafana":"dash"}', 'test',$3),
		  ($2, 'dash', 'grafana', '{}', 'test',$3)`, uuid.New(), uuid.New(), owner.AccountID)
	require.NoError(t, err)

	const source = `{"id":"data","component":"src.prometheus","connection":"metrics","properties":{"query":"up"}}`

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=2 where name='metrics'",
	)
	require.NoError(t, err)

	input := ReportInput{DSL: writeValidationDSL(source, "")}

	var invalid *ReportValidationError

	denied := func(err error) {
		t.Helper()
		require.ErrorAs(t, err, &invalid)
		require.Len(t, invalid.Result.Fields, 1)
		require.Equal(t, "connection_not_found", invalid.Result.Fields[0].Code)
	}
	denied(NewReportWriter(pool, nil).ValidateCreate(ctx, input))

	actor, _ := auth.PrincipalFrom(ctx)
	q := sqlcgen.New(pool)
	available, err := q.ListConnectionNames(
		ctx,
		sqlcgen.ListConnectionNamesParams{Actor: accessUUID(actor.AccountID)},
	)
	require.NoError(t, err)
	require.Empty(t, available)

	_, err = pool.Exec(
		ctx,
		"update source_access set everyone_mask=2 where name='dash'",
	)
	require.NoError(t, err)

	available, err = q.ListConnectionNames(
		ctx,
		sqlcgen.ListConnectionNamesParams{Actor: accessUUID(actor.AccountID)},
	)
	require.NoError(t, err)
	require.Len(t, available, 2)

	// Внешняя транзакция удерживает блокировки после возврата Create.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	writer := NewReportWriter(tx, nil)
	mismatch := strings.Replace(source, "metrics", "dash", 1)

	_, err = writer.Create(
		ctx,
		ReportInput{DSL: writeValidationDSL(mismatch, "")},
	)
	require.ErrorAs(t, err, &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(t, "connection_kind_mismatch", invalid.Result.Fields[0].Code)

	raw := writeValidationDSL(
		source,
		`"x-ui":{ "z": [1,   2], "a" : {"x":true} },`,
	)
	created, err := writer.Create(ctx, ReportInput{DSL: raw})
	require.NoError(t, err)
	require.False(t, created.AllAccess)

	for _, name := range []string{"metrics", "dash"} {
		_, err = pool.Exec(
			ctx,
			"select id from connections where name = $1 for update nowait",
			name,
		)

		var conflict *pgconn.PgError

		require.ErrorAs(t, err, &conflict, name)
		require.Equal(t, "55P03", conflict.Code, name)
	}

	require.NoError(t, tx.Commit(ctx))

	row, err := q.GetReportRowByID(ctx, created.ID)
	require.NoError(t, err)
	require.False(t, row.Active)
	require.Equal(t, raw, row.Dsl)

	finder := deps.NewConnectionUsageFinder(q)
	usages, err := finder.Find(ctx, connection.Grafana, "dash")
	require.NoError(t, err)
	require.Len(t, usages, 1)
	require.Equal(t, "report", usages[0].ReportName)
	require.Equal(t, []string{"data"}, usages[0].NodeIDs)

	revoke, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = revoke.Rollback(ctx) }()

	_, err = revoke.Exec(
		ctx,
		"select id from connections where name='dash' for update",
	)
	require.NoError(t, err)

	_, err = revoke.Exec(
		ctx,
		"update source_access set everyone_mask=0 where name='dash'",
	)
	require.NoError(t, err)

	pending := make(chan error, 1)
	go func() { pending <- NewReportWriter(pool, nil).ValidateCreate(ctx, input) }()

	require.Eventually(t, func() bool {
		var blocked bool

		e := pool.QueryRow(ctx, `select exists(select from pg_stat_activity where $1=any(pg_blocking_pids(pid)))`, revoke.Conn().PgConn().PID()).
			Scan(&blocked)

		return e == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, revoke.Commit(ctx))
	denied(<-pending)
}
