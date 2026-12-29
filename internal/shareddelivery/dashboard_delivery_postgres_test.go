package shareddelivery

import (
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardDeliveryUsage(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	store := NewStore(pool)
	admin, owner, dashboard, cron, recipient := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{AccountID: admin})

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: admin, Method: audit.MethodToken},
	)

	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}

	exec(`insert into accounts(id,login,display_name,source,role,password_hash)
 values ($1,'admin','Admin','local','admin','unused'),($2,'owner','Owner','local','editor','unused')`, admin, owner)
	exec(
		"insert into dashboards(id,owner_id,name,description,draft) values ($1,$2,'test','','{}')",
		dashboard,
		owner,
	)
	exec(
		"insert into crons(public_id,name,cron) values ($1,'cron','0 8 * * *')",
		cron,
	)
	exec(
		"insert into recipients(public_id,name,type,remote_path) values ($1,'share','smb','reports')",
		recipient,
	)
	exec(
		`insert into dashboard_deliveries(dashboard_id,account_id,cron_id,recipient_id,snapshot,revision)
 values ($1,$2,$3,$4,'{}',$5)`,
		dashboard,
		owner,
		cron,
		recipient,
		uuid.New(),
	)

	resources := map[uuid.UUID]Kind{cron: Cron, recipient: Recipient}
	for id, kind := range resources {
		entity, usage, err := store.Get(ctx, kind, id)
		require.NoError(t, err)
		require.True(t, usage.Incomplete)
		require.Empty(t, usage.Reports)

		_, err = store.Delete(ctx, kind, id, entity.Revision)

		var blocked *InUseError

		require.ErrorAs(t, err, &blocked)
		require.True(t, blocked.Usage.Incomplete)
	}

	exec("delete from dashboard_deliveries where dashboard_id=$1", dashboard)

	for id, kind := range resources {
		entity, usage, err := store.Get(ctx, kind, id)
		require.NoError(t, err)
		require.False(t, usage.Incomplete)

		_, err = store.Delete(ctx, kind, id, entity.Revision)
		require.NoError(t, err)
	}
}
