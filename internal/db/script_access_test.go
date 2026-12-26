package db_test

import (
	"testing"

	"prism/internal/db/sqlcgen"
	"prism/internal/testpostgres"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestScriptPermissions(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	_, err := pool.Exec(ctx, `
		insert into accounts(id, login, role, source)
		select md5(n)::uuid, n, case when n='viewer' then 'viewer' else 'editor' end, 'local'
		from unnest(array['owner','member','other','viewer']) n;
		insert into access_groups(id,name,name_norm) select md5(n)::uuid,n,n from unnest(array['a','b']) n;
		insert into account_groups select a.id,g.id from accounts a cross join access_groups g
		where login in ('owner','member');
		insert into lua_scripts(name,script,public_id) values ('lib','return 1',md5('lib')::uuid);
		insert into script_access(script_id, creator_id, owner_id)
		select id,md5('owner')::uuid,md5('owner')::uuid from lua_scripts;
	`)
	require.NoError(t, err)

	check := func(want []int32) {
		t.Helper()

		var got []int32

		scanErr := pool.QueryRow(ctx, `select array_agg(script_permissions(s.id,a.id) order by a.login)
			from accounts a cross join lua_scripts s`).
			Scan(&got)
		require.NoError(t, scanErr)
		require.Equal(t, want, got)
	}
	check([]int32{0, 0, 7, 0})

	t.Run("access locked until DSL commit", func(t *testing.T) {
		tx, beginErr := pool.Begin(ctx)
		require.NoError(t, beginErr)

		defer func() { _ = tx.Rollback(ctx) }()

		_, lockErr := sqlcgen.New(tx).LockReportScript(ctx, "lib")
		require.NoError(t, lockErr)

		_, writeErr := pool.Exec(
			ctx,
			"select script_id from script_access for update nowait",
		)

		var pgErr *pgconn.PgError

		require.ErrorAs(t, writeErr, &pgErr)
		require.Equal(t, "55P03", pgErr.Code)
	})

	_, err = pool.Exec(ctx, `
		insert into script_access_groups select s.id,g.id from lua_scripts s cross join access_groups g;
		update script_access set owner_mask=5, group_mask=2, everyone_mask=1;
	`)
	require.NoError(t, err)
	check([]int32{3, 1, 7, 0})

	_, err = pool.Exec(ctx, "delete from accounts where login='owner'")
	require.NoError(t, err)
	check([]int32{0, 0, 0})

	_, err = pool.Exec(
		ctx,
		"update accounts set role='admin' where login='other'",
	)
	require.NoError(t, err)
	check([]int32{0, 7, 0})

	_, err = pool.Exec(
		ctx,
		"update accounts set disabled=true where login='other'",
	)
	require.NoError(t, err)
	check([]int32{0, 0, 0})

	var mismatches int

	err = pool.QueryRow(ctx, `
		select count(*) from generate_series(0,7) o, generate_series(0,7) g, generate_series(0,7) e,
			generate_series(0,7) allowed, unnest(array[true,false]) owns, unnest(array[true,false]) member
		where object_permissions(o,g,e,owns,member,allowed) <>
			((e | (o * owns::int) | (g * member::int)) & allowed)
	`).Scan(&mismatches)
	require.NoError(t, err)
	require.Zero(t, mismatches)
}
