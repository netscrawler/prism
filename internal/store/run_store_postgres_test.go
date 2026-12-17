package store

import (
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresPreviousStatusIgnoresCancelledRuns(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	reportID, completedID := uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `
		insert into runs (id, report_id, kind, state, finished_at)
		values ($1, $4, 'cron', 'failed', now() - interval '2 minutes'),
		       ($2, $4, 'cron', 'cancelled', now() - interval '1 minute'),
		       ($3, $4, 'manual', 'succeeded', now())
	`, uuid.New(), uuid.New(), completedID, reportID)
	require.NoError(t, err)

	status, found, err := NewRunStore(pool, 0).PreviousStatus(ctx, completedID)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, models.RunStatusFailed, status)
}

func TestPostgresRunRetentionDeletesOnlyOldTerminalRuns(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	cutoff := time.Now().Add(-365 * 24 * time.Hour)
	old := cutoff.Add(-time.Hour)
	recent := cutoff.Add(time.Hour)
	queuedID, protectedID, accountID := uuid.New(), uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `
		insert into runs (id, kind, state, report_name, created_at, finished_at)
		values ($1, 'test', 'failed', 'purge', $5, $5),
		       ($2, 'test', 'succeeded', 'recent', $5, $6),
		       ($3, 'test', 'queued', 'queued', $5, $5),
		       ($4, 'test', 'running', 'running', $5, $5),
		       ($7, 'test', 'succeeded', 'protected', $5, $5)
	`, uuid.New(), uuid.New(), queuedID, uuid.New(), old, recent, protectedID)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"insert into accounts (id,login,role,source) values ($1,'editor','editor','local')",
		accountID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into idempotency_keys (account_id,key,fingerprint,run_id,created_at)
		values ($1,'active',decode('01','hex'),$2,statement_timestamp()),
		       ($1,'expired',decode('02','hex'),$3,statement_timestamp() - interval '24 hours')
	`, accountID, protectedID, queuedID)
	require.NoError(t, err)

	deleted, err := NewRunStore(pool, 0).PurgeJournal(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)

	var remaining []string

	err = pool.QueryRow(ctx, "select array_agg(report_name order by report_name) from runs").
		Scan(&remaining)
	require.NoError(t, err)
	require.Equal(
		t,
		[]string{"protected", "queued", "recent", "running"},
		remaining,
	)

	err = pool.QueryRow(ctx, "select array_agg(key order by key) from idempotency_keys").
		Scan(&remaining)
	require.NoError(t, err)
	require.Equal(t, []string{"active", "expired"}, remaining)

	require.NoError(t, sqlcgen.New(pool).DeleteExpiredRunIdempotencyKeys(ctx))

	err = pool.QueryRow(ctx, "select array_agg(key order by key) from idempotency_keys").
		Scan(&remaining)
	require.NoError(t, err)
	require.Equal(t, []string{"active"}, remaining)
}
