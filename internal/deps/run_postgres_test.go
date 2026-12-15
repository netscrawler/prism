package deps

import (
	"encoding/json"
	"testing"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/runqueue"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresFindPendingRunDependencies(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	q := sqlcgen.New(pool)
	runID, connectionID := uuid.New(), uuid.New()
	snapshot, err := json.Marshal(runqueue.Snapshot{
		RecipientIDs: []int32{10},
		ChatIDs:      []int32{20},
		Scripts:      map[string]string{"library": "return 1"},
		Secrets: map[string]runqueue.DependencyStamp{
			"secret": {ID: uuid.New()},
		},
		Connections: []runqueue.ConnectionStamp{{
			ID: connectionID, Kind: "http", Name: "integration",
		}},
	})
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into runs (id, kind, state, cron_id, snapshot)
		values ($1, 'web', 'queued', 30, $2),
		       ($3, 'web', 'failed', 30, $2),
		       ($4, 'public', 'running', null, '{"secrets":null}')
	`, runID, snapshot, uuid.New(), uuid.New())
	require.NoError(t, err)

	for _, resource := range []struct {
		kind string
		id   int32
	}{
		{"recipient", 10}, {"chat", 20}, {"cron", 30},
	} {
		hits, lookupErr := RunsUsingDeliveryResource(
			ctx,
			q,
			resource.kind,
			resource.id,
		)
		require.NoError(t, lookupErr)
		require.Equal(t, []uuid.UUID{runID}, hits)

		hits, lookupErr = RunsUsingDeliveryResource(
			ctx,
			q,
			resource.kind,
			resource.id+1,
		)
		require.NoError(t, lookupErr)
		require.Empty(t, hits)
	}

	for _, config := range []bool{false, true} {
		hits, lookupErr := q.ListRunsUsingConnection(
			ctx,
			sqlcgen.ListRunsUsingConnectionParams{
				ConnectionID:   pgtype.UUID{Bytes: connectionID, Valid: true},
				ConfigMode:     config,
				ConnectionName: "integration",
				ConnectionKind: "http",
			},
		)
		require.NoError(t, lookupErr)
		require.Equal(t, []pgtype.UUID{{Bytes: runID, Valid: true}}, hits)
	}

	secrets, err := RunsUsingSecrets(ctx, q, []string{"secret", "unknown"})
	require.NoError(t, err)
	require.Equal(t, map[string][]uuid.UUID{"secret": {runID}}, secrets)

	scripts, err := RunsUsingScript(ctx, q, "library")
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{runID}, scripts)

	scripts, err = RunsUsingScript(ctx, q, "unknown")
	require.NoError(t, err)
	require.Empty(t, scripts)
}
