package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/testpostgres"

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

	_, err := pool.Exec(ctx, `
		insert into connections(id, name, kind, properties, updated_by_login) values
		  ($1, 'metrics', 'prometheus', '{"grafana":"dash"}', 'test'),
		  ($2, 'dash', 'grafana', '{}', 'test')`, uuid.New(), uuid.New())
	require.NoError(t, err)

	const source = `{"id":"data","component":"src.prometheus","connection":"metrics","properties":{"query":"up"}}`

	// Внешняя транзакция удерживает блокировки после возврата Create.
	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	writer := NewReportWriter(tx, nil)
	mismatch := strings.Replace(source, "metrics", "dash", 1)

	var invalid *ReportValidationError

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

	q := sqlcgen.New(pool)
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
}
