package service

import (
	"encoding/base64"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresSecretWritesRequireAuditAndCurrentPermission(t *testing.T) {
	t.Parallel()

	const name = "billing"

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	id := uuid.New()
	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'secretadmin', 'Admin', 'local', 'admin', 'unused')
	`, id)
	require.NoError(t, err)

	ctx = auth.WithPrincipal(ctx, auth.Principal{
		AccountID: id, Login: "secretadmin", Role: auth.RoleAdmin,
	})

	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	writer := NewSecretWriter(pool, key, nil)

	_, err = writer.Create(ctx, name, "example.test", "plaintext")
	require.ErrorContains(t, err, "audit: no actor")

	var count int

	err = pool.QueryRow(ctx, "select count(*) from secrets where name = $1", name).
		Scan(&count)
	require.NoError(t, err)
	require.Zero(t, count)

	ctx = audit.WithActor(ctx, audit.Actor{
		ID: id, Login: "secretadmin", Method: audit.MethodToken,
	})
	_, err = pool.Exec(
		ctx,
		"update accounts set role = 'editor' where id = $1",
		id,
	)
	require.NoError(t, err)

	_, err = writer.Create(ctx, name, "example.test", "plaintext")
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
}
