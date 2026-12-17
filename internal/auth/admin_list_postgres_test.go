package auth

import (
	"testing"

	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresAdminListGroups(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	alpha, beta, gamma := uuid.New(), uuid.New(), uuid.New()
	zulu, able := uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `
		insert into accounts(id, login, source, role) values
		($1, 'alpha', 'local', 'viewer'), ($2, 'beta', 'local', 'viewer'), ($3, 'gamma', 'local', 'viewer')
	`, alpha, beta, gamma)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into access_groups(id, name, name_norm) values
		($1, 'Zulu', 'zulu'), ($2, 'Able', 'able')
	`, zulu, able)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into account_groups(account_id, group_id) values ($1, $2), ($1, $3), ($4, $3)
	`, beta, zulu, able, gamma)
	require.NoError(t, err)

	admin := NewAdmin(pool)
	page, total, err := admin.List(ctx, AdminListFilter{Limit: 2})
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.Len(t, page, 2)
	require.Equal(t, alpha, page[0].ID)
	require.NotNil(t, page[0].Groups)
	require.Empty(t, page[0].Groups)
	require.Equal(t, beta, page[1].ID)
	require.Equal(
		t,
		[]AccountGroup{{ID: able, Name: "Able"}, {ID: zulu, Name: "Zulu"}},
		page[1].Groups,
	)

	page, total, err = admin.List(ctx, AdminListFilter{Limit: 2, Offset: 2})
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.Len(t, page, 1)
	require.Equal(t, gamma, page[0].ID)
	require.Equal(t, []AccountGroup{{ID: able, Name: "Able"}}, page[0].Groups)

	page, total, err = admin.List(ctx, AdminListFilter{Limit: 2, Offset: 3})
	require.NoError(t, err)
	require.EqualValues(t, 3, total)
	require.NotNil(t, page)
	require.Empty(t, page)
}
