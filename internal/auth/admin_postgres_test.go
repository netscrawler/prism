package auth

import (
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

// TestPostgresAdminConcurrentDemotions проверяет встречное понижение двух последних local-admin.
func TestPostgresAdminConcurrentDemotions(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	config := testpostgres.NewPool(t, "../../migrations/init.sql").Config()

	config.ConnConfig.RuntimeParams["default_transaction_isolation"] = "repeatable read"

	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	first, second := uuid.New(), uuid.New()

	_, err = pool.Exec(ctx, `
		insert into accounts(id, login, source, role)
		values ($1, 'first', 'local', 'admin'), ($2, 'second', 'local', 'admin')
	`, first, second)
	require.NoError(t, err)

	// Остановим обе транзакции на чтении групп, когда каждая уже удерживает свою строку.
	gate, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = gate.Rollback(ctx) }()

	_, err = gate.Exec(
		ctx,
		"lock table account_groups in access exclusive mode",
	)
	require.NoError(t, err)

	admin := NewAdmin(pool)
	results := make(chan error, 2)
	demote := func(actor, target uuid.UUID, login string) {
		request := audit.WithActor(
			ctx,
			audit.Actor{ID: actor, Login: login, Method: audit.MethodSession},
		)
		_, updateErr := admin.Update(request, actor, target, AdminUpdate{
			ExpectedRevision: 1, Role: RoleViewer,
		})

		results <- updateErr
	}

	go demote(first, second, "first")
	go demote(second, first, "second")

	require.Eventually(t, func() bool {
		var waiting int

		queryErr := gate.QueryRow(ctx, `
			select count(*) from pg_locks
			where relation = 'account_groups'::regclass and not granted
		`).Scan(&waiting)

		return queryErr == nil && waiting == 2
	}, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, gate.Commit(ctx))

	success, rejected := <-results, <-results
	if success != nil {
		success, rejected = rejected, success
	}

	require.NoError(t, success)
	require.ErrorIs(t, rejected, ErrLastLocalAdmin)

	var remaining int

	err = pool.QueryRow(ctx, `
		select count(*) from accounts where source = 'local' and role = 'admin' and not disabled
	`).Scan(&remaining)
	require.NoError(t, err)
	require.Equal(t, 1, remaining)
}
