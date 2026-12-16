package auth

import (
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresAdminUpdateRevokesPublicLinksOnlyOnLossOfPublishing(
	t *testing.T,
) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	actor, author, report, link := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ctx := audit.WithActor(t.Context(), audit.Actor{
		ID: actor, Login: "admin", Method: audit.MethodSession,
	})

	_, err := pool.Exec(ctx, `
		insert into accounts(id, login, source, role)
		values ($1, 'admin', 'local', 'admin'), ($2, 'author', 'local', 'admin')
	`, actor, author)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into reports(id, name, dsl, active, all_access)
		values ($1, 'report', '{}', true, true)
	`, report)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into public_links(id, report_id, token_hash, author_id)
		values ($1, $2, decode(repeat('ab', 32), 'hex'), $3)
	`, link, report, author)
	require.NoError(t, err)

	admin := NewAdmin(pool)
	update := AdminUpdate{
		ExpectedRevision: 1, DisplayName: "Author", Role: RoleEditor,
		Permissions: []string{string(PermPublishReports)},
	}
	account, err := admin.Update(ctx, actor, author, update)
	require.NoError(t, err)

	var revoked, allAccess, noExpiry bool

	err = pool.QueryRow(ctx, `select revoked_at is not null from public_links where id = $1`, link).
		Scan(&revoked)
	require.NoError(t, err)
	require.False(t, revoked)

	update.ExpectedRevision = account.Revision
	update.Permissions = nil
	_, err = admin.Update(ctx, actor, author, update)
	require.NoError(t, err)

	var reason string

	err = pool.QueryRow(ctx, `
		select l.revoked_at is not null, l.revoke_reason, l.expires_at is null, r.all_access
		from public_links l join reports r on r.id = l.report_id where l.id = $1
	`, link).Scan(&revoked, &reason, &noExpiry, &allAccess)
	require.NoError(t, err)
	require.True(t, revoked)
	require.Equal(t, "author_access_revoked", reason)
	require.True(t, noExpiry)
	require.True(t, allAccess)
}
