package app

import (
	"context"
	"os"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

func TestBootstrapAdminWebDisabled(t *testing.T) {
	t.Setenv(bootstrapPasswordEnv, "unused initial password")
	t.Setenv("SBOT_BOOTSTRAP_ADMIN_PASSWORD", "obsolete initial password")
	require.NoError(t, bootstrapAdmin(t.Context(), nil, false))

	_, present := os.LookupEnv(bootstrapPasswordEnv)
	require.False(t, present)

	_, present = os.LookupEnv("SBOT_BOOTSTRAP_ADMIN_PASSWORD")
	require.False(t, present)
}

func TestBootstrapAdmin(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")

	const password = " initial password "

	// Два экземпляра имеют собственное окружение, но общую БД.
	t.Setenv(bootstrapPasswordEnv, password)

	var starts errgroup.Group

	starts.Go(func() error { return bootstrapAdmin(ctx, pool, true) })
	starts.Go(func() error { return ensureFirstAdmin(ctx, pool, password) })
	require.NoError(t, starts.Wait())

	_, present := os.LookupEnv(bootstrapPasswordEnv)
	require.False(t, present)

	var hash string

	require.NoError(t, pool.QueryRow(ctx, `
		select password_hash from accounts where login = 'admin' and source = 'local'
		and role = 'admin' and must_change_password and not disabled`).Scan(&hash))
	require.True(t, auth.CheckPassword(hash, password))

	t.Setenv(bootstrapPasswordEnv, "different initial password")
	require.NoError(t, bootstrapAdmin(ctx, pool, true))

	_, present = os.LookupEnv(bootstrapPasswordEnv)
	require.False(t, present)

	var unchanged bool

	require.NoError(t, pool.QueryRow(ctx, `
		select count(*) = 1 and bool_and(password_hash = $1) from accounts`,
		hash).Scan(&unchanged))
	require.True(t, unchanged)

	var (
		events  int
		details string
	)

	require.NoError(t, pool.QueryRow(ctx, `
		select (select count(*) from audit_events), details::text
		from audit_events where actor_id is null and actor_login = 'system:bootstrap'
		and method = 'system' and request_id <> '' and action = 'account.create'
		and object_type = 'account' and object_key = 'admin'
		and result = 'success'`).Scan(&events, &details))
	require.Equal(t, 1, events)
	require.NotContains(t, details, password)
	require.NotContains(t, details, hash)
}

func TestBootstrapAdminSkipsExistingAccounts(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")

	for _, source := range []string{"local", "ldap"} {
		_, err := pool.Exec(ctx, `
			insert into accounts(id, login, source, role, disabled)
			values ($1, 'other', $2, 'viewer', $2 = 'local')`, uuid.New(), source)
		require.NoError(t, err)

		t.Setenv(bootstrapPasswordEnv, "invalid")
		require.NoError(t, bootstrapAdmin(ctx, pool, true))

		var untouched bool

		require.NoError(t, pool.QueryRow(ctx, `
			select (select count(*) from accounts) = 1
			and not exists (select from audit_events)`,
		).Scan(&untouched))
		require.True(t, untouched)

		_, err = pool.Exec(ctx, "delete from accounts")
		require.NoError(t, err)
	}
}

func TestBootstrapAdminRestartDuringWrite(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	_, err := pool.Exec(ctx, `
		insert into accounts(id, login, source, role)
		values ($1, 'other', 'local', 'viewer')`,
		uuid.New())
	require.NoError(t, err)
	t.Setenv(bootstrapPasswordEnv, "")

	// Обычный рестарт без пароля не должен ждать завершения чужой записи.
	require.NoError(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		const update = "update accounts set failed_logins = 1"

		if _, err := tx.Exec(ctx, update); err != nil {
			return err
		}

		startCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()

		return bootstrapAdmin(startCtx, pool, true)
	}))
}

func TestBootstrapAdminFailure(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	_, err := pool.Exec(
		ctx, "alter table audit_events add check (action <> 'account.create')",
	)
	require.NoError(t, err)

	for _, tc := range []struct{ password, want string }{
		{"", bootstrapPasswordEnv},
		{"too-short", bootstrapPasswordEnv},
		{"valid password for rollback", "insert audit event"},
	} {
		t.Setenv(bootstrapPasswordEnv, tc.password)

		err = bootstrapAdmin(ctx, pool, true)
		require.ErrorContains(t, err, tc.want)

		if tc.password != "" {
			require.NotContains(t, err.Error(), tc.password)
		}

		_, present := os.LookupEnv(bootstrapPasswordEnv)
		require.False(t, present)

		var count int

		row := pool.QueryRow(ctx, "select count(*) from accounts")
		require.NoError(t, row.Scan(&count))
		require.Zero(t, count)
	}
}
