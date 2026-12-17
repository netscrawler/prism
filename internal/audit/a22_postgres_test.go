package audit_test

import (
	"net/netip"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresAuditOmitsPasswords(t *testing.T) {
	t.Parallel()

	const (
		current = "A22-current-fixture!"
		next    = "A22-next-fixture!"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	id := uuid.New()
	hash, err := auth.HashPassword(current)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into accounts (id, login, source, role, password_hash)
		values ($1, 'audit-password', 'local', 'viewer', $2)
	`, id, hash)
	require.NoError(t, err)

	_, _, _, err = auth.NewSessions(pool).ChangePassword(
		ctx, id, current, next, netip.Addr{}, "",
	)
	require.NoError(t, err)

	var events, leaks int

	err = pool.QueryRow(ctx, `
		select count(*) filter (where action = 'password.change' and result = 'success' and actor_id = $1),
		       count(*) filter (where strpos(details::text, $2) > 0 or strpos(details::text, $3) > 0)
		from audit_events
	`, id, current, next).Scan(&events, &leaks)
	require.NoError(t, err)
	require.Equal(t, 1, events)
	require.Zero(t, leaks)
}
