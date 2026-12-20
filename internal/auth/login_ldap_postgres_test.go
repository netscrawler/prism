package auth

import (
	"testing"

	"prism/internal/audit"
	"prism/internal/auth/ldap"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestPostgresLDAPLoginAfterTombstoneRemoval проверяет выдачу нового ID после снятия запрета.
func TestPostgresLDAPLoginAfterTombstoneRemoval(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	actor := uuid.New()
	group := ldap.Group{GUID: uuid.New(), DN: "cn=viewers,dc=example"}
	user := ldap.User{
		GUID:   uuid.New(),
		Login:  "ivanov",
		Groups: []ldap.Group{group},
	}

	_, err := pool.Exec(ctx, `
		insert into accounts(id, login, source, role) values ($1, 'admin', 'local', 'admin')
	`, actor)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into ldap_mappings(id, ad_group_guid, ad_group_dn, kind, role)
		values ($1, $2, $3, 'role', 'viewer')
	`, uuid.New(), group.GUID, group.DN)
	require.NoError(t, err)

	login := NewLogin(pool)
	login.SetDirectory(ldapDirectory(user))

	first, err := login.Check(ctx, user.Login, testPW, testIP)
	require.NoError(t, err)

	admin := NewAdmin(pool)
	request := audit.WithActor(
		ctx,
		audit.Actor{ID: actor, Login: "admin", Method: audit.MethodSession},
	)
	require.NoError(t, admin.Delete(request, actor, first.ID))

	_, err = login.Check(ctx, user.Login, testPW, testIP)
	require.ErrorIs(t, err, ErrInvalidCredentials)

	bans, _, err := admin.ListLDAPTombstones(request, 1, 0)
	require.NoError(t, err)
	require.Len(t, bans, 1)
	require.Equal(t, user.GUID, bans[0].ObjectGUID)
	require.NoError(t, admin.DeleteLDAPTombstone(request, bans[0].ID))

	second, err := login.Check(ctx, user.Login, testPW, testIP)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
}
