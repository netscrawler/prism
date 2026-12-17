package store

import (
	"context"
	"testing"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/testpostgres"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPostgresSchedulerRevisionAndNotification(t *testing.T) {
	base := testpostgres.NewPool(t, "../../migrations/init.sql")
	config := base.Config()

	config.MaxConns = 1

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	store := NewCronStore(
		pool,
		runqueue.New(pool, 2, 100, time.Minute, time.Minute),
		RunSnapshots{},
	)

	changes := make(chan struct{}, 1)
	listenerDone := make(chan error, 1)

	go func() { listenerDone <- store.ListenScheduleChanges(ctx, changes) }()

	defer func() {
		cancel()
		require.ErrorIs(t, <-listenerDone, context.Canceled)
	}()

	awaitScheduleNotification(ctx, t, changes)

	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	uncommitted, err := db.BumpSchedulerRevision(ctx, sqlcgen.New(tx))
	require.NoError(t, err)
	require.Equal(t, int64(2), uncommitted.DesiredRevision)
	require.NoError(t, tx.Rollback(ctx))

	revision, updatedAt, err := store.LoadSchedulerRevision(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), revision)
	require.False(t, updatedAt.IsZero())

	require.NoError(t, db.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		status, bumpErr := db.BumpSchedulerRevision(ctx, q)
		if bumpErr == nil {
			require.Equal(t, models.SchedulerStatus{
				DesiredRevision: 2, AppliedRevision: 0, State: "pending",
			}, status)
		}

		return bumpErr
	}))
	awaitScheduleNotification(ctx, t, changes)

	_, after, err := store.LoadSchedulerRevision(ctx)
	require.NoError(t, err)
	require.True(t, after.After(updatedAt))

	applied, err := store.MarkSchedulerApplied(ctx, 1)
	require.NoError(t, err)
	require.False(t, applied)
	require.NoError(t, store.MarkSchedulerError(ctx, 2, "invalid_cron"))

	state, err := sqlcgen.New(pool).GetSchedulerState(ctx)
	require.NoError(t, err)
	require.Equal(t, "error", state.State)
	require.NotNil(t, state.ErrorCode)
	require.Equal(t, "invalid_cron", *state.ErrorCode)
	require.True(t, after.Equal(state.UpdatedAt.Time))

	applied, err = store.MarkSchedulerApplied(ctx, 2)
	require.NoError(t, err)
	require.True(t, applied)
	require.NoError(t, store.MarkSchedulerError(ctx, 1, "invalid_cron"))

	state, err = sqlcgen.New(pool).GetSchedulerState(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(2), state.AppliedRevision)
	require.Equal(t, "applied", state.State)
	require.Nil(t, state.ErrorCode)
}

func TestPostgresClaimScheduledTick(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	store := NewCronStore(
		pool,
		runqueue.New(pool, 2, 100, time.Minute, time.Minute),
		RunSnapshots{},
	)

	_, err := pool.Exec(ctx, `
		insert into crons (public_id, cron, name, is_active, event_type) values
			('00000000-0000-0000-0000-000000000001', '* * * * *', 'gen', true, 0),
			('00000000-0000-0000-0000-000000000002', '* * * * *', 'cleanup', true, 1),
			('00000000-0000-0000-0000-000000000003', '* * * * *', 'disabled-cron', false, 0),
			('00000000-0000-0000-0000-000000000008', '* * * * *', 'other-cron', true, 0);
		insert into reports (id, name, dsl, active, archived) values
			('00000000-0000-0000-0000-000000000004', 'first', '{"schema_version":2}', true, false),
			('00000000-0000-0000-0000-000000000005', 'second', '{"schema_version":2}', true, false),
			('00000000-0000-0000-0000-000000000006', 'disabled', '{}', false, false),
			('00000000-0000-0000-0000-000000000007', 'archived', '{}', true, true),
			('00000000-0000-0000-0000-000000000009', 'other-report', '{"schema_version":2}', true, false);
		insert into report_crons (report_id, cron_id)
		select r.id, c.id from reports r cross join crons c
		where (c.name in ('gen', 'disabled-cron') and r.name <> 'other-report')
		   or (c.name = 'other-cron' and r.name = 'other-report');
	`)
	require.NoError(t, err)

	at := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	unit := models.SheduleUnit{Name: "gen"}

	names, err := store.ClaimScheduledTick(ctx, unit, 1, at)
	require.NoError(t, err)
	require.Empty(t, names)

	names, err = store.ClaimScheduledTick(ctx, unit, 1, at)
	require.NoError(t, err)
	require.Empty(t, names)

	names, err = store.ClaimScheduledTick(
		ctx,
		models.SheduleUnit{Name: "disabled-cron"},
		1,
		at,
	)
	require.NoError(t, err)
	require.Empty(t, names)

	require.NoError(t, db.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		_, bumpErr := db.BumpSchedulerRevision(ctx, q)

		return bumpErr
	}))

	names, err = store.ClaimScheduledTick(ctx, unit, 1, at.Add(time.Minute))
	require.NoError(t, err)
	require.Empty(t, names)

	names, err = store.ClaimScheduledTick(ctx, unit, 2, at)
	require.NoError(t, err)
	require.Empty(t, names)

	names, err = store.ClaimScheduledTick(ctx, unit, 2, at.Add(time.Minute))
	require.NoError(t, err)
	require.Empty(t, names)

	var (
		queued  []string
		skipped int
	)

	err = pool.QueryRow(ctx, `
		select array_agg(r.report_name order by r.report_name) filter (where r.state = 'queued'),
		       count(*) filter (where r.skip_reason = 'busy')
		from runs r
	`).Scan(&queued, &skipped)
	require.NoError(t, err)
	require.Equal(t, []string{"first", "second"}, queued)
	require.Equal(t, 2, skipped)

	cleanup := models.SheduleUnit{
		Name:      "cleanup",
		EventType: int(models.EventTypeDeleteSentReport),
	}

	names, err = store.ClaimScheduledTick(ctx, cleanup, 2, at)
	require.NoError(t, err)
	require.Equal(t, []string{"cleanup"}, names)

	names, err = store.ClaimScheduledTick(ctx, cleanup, 2, at)
	require.NoError(t, err)
	require.Empty(t, names)

	full := NewCronStore(
		pool,
		runqueue.New(pool, 2, 2, time.Minute, time.Minute),
		RunSnapshots{},
	)
	for range 2 {
		names, err = full.ClaimScheduledTick(
			ctx,
			unit,
			2,
			at.Add(2*time.Minute),
		)
		require.NoError(t, err)
		require.Empty(t, names)
	}

	err = pool.QueryRow(ctx, "select count(*) from runs where state='skipped' and skip_reason='queue_full'").
		Scan(&skipped)
	require.NoError(t, err)
	require.Equal(t, 2, skipped)
}

func awaitScheduleNotification(
	ctx context.Context,
	t *testing.T,
	changes <-chan struct{},
) {
	t.Helper()

	select {
	case <-changes:
	case <-ctx.Done():
		t.Fatal("scheduler notification timed out")
	}
}
