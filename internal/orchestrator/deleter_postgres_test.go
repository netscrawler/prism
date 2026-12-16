package orchestrator

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

type removeMessageFunc func(context.Context, models.SentMessage) error

func (f removeMessageFunc) DeleteMsg(
	ctx context.Context,
	msg models.SentMessage,
) error {
	return f(ctx, msg)
}

type cleanupAlertFunc func(context.Context, string) error

func (f cleanupAlertFunc) Alert(ctx context.Context, text string) error {
	return f(ctx, text)
}

func TestPostgresCleanupAfterDowntimeAndReportDeletion(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx := t.Context()
	reportID, sourceID, tgID, maxID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	now := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)

	_, err := pool.Exec(
		ctx,
		"insert into reports(id, name, dsl, archived) values ($1, 'daily', '{}', true)",
		reportID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into runs(id, kind, state, report_id, report_name)
		values ($1, 'cron', 'succeeded', $2, 'daily')
	`, sourceID, reportID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into delete_obligations(id, channel, chat_id, thread_id, message_id, due_at, source_run_id)
		values ($1, 'tg', -42, 7, '56', $3, $4),
		       ($2, 'max', 71, 0, 'mid', $3, $4)
	`, tgID, maxID, now.Add(-8*time.Hour), sourceID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, "delete from reports where id = $1", reportID)
	require.NoError(t, err)

	var (
		removedTG, removedMax []models.SentMessage
		alerts                []string
	)

	tg := removeMessageFunc(
		func(ctx context.Context, msg models.SentMessage) error {
			busy, lookupErr := sqlcgen.New(pool).
				ReportHasUnfinishedRuns(ctx, pgtype.UUID{Bytes: reportID, Valid: true})
			if lookupErr != nil {
				return lookupErr
			}

			if busy {
				return errors.New("cleanup is blocking report deletion")
			}

			removedTG = append(removedTG, msg)

			return nil
		},
	)
	maxAdapter := removeMessageFunc(
		func(_ context.Context, msg models.SentMessage) error {
			removedMax = append(removedMax, msg)

			return errors.New("private upstream error")
		},
	)
	alerter := cleanupAlertFunc(func(_ context.Context, text string) error {
		alerts = append(alerts, text)

		return nil
	})
	d := NewDeleter(
		pool,
		nil,
		tg,
		maxAdapter,
		alerter,
		time.UTC,
		slog.New(slog.DiscardHandler),
	)

	d.now = func() time.Time { return now }

	runCleanupAtStartup(t, d, func() bool {
		var count int

		lookupErr := pool.QueryRow(ctx, "select count(*) from runs where kind = 'cleanup' and finished_at is not null").
			Scan(&count)

		return lookupErr == nil && count == 2
	})

	require.Len(t, removedTG, 1)
	require.EqualValues(t, -42, removedTG[0].ChatID)
	require.Equal(t, 56, removedTG[0].MessageID)
	require.Equal(t, 7, removedTG[0].ThreadID)
	require.Len(t, removedMax, 1)
	require.Equal(t, "mid", *removedMax[0].MessageIDStr)
	require.Empty(t, alerts)

	var (
		firstRunID    uuid.UUID
		firstFinished time.Time
	)

	err = pool.QueryRow(ctx, `
		select id, finished_at from runs
		where snapshot ->> 'cleanup_obligation_id' = $1::uuid::text
		  and state = 'failed' and error_code = 'cleanup_failed'
	`, maxID).Scan(&firstRunID, &firstFinished)
	require.NoError(t, err)

	now = now.Add(59 * time.Minute)

	d.runDue(ctx)
	require.Len(t, removedMax, 1)

	now = firstFinished.Add(cleanupRetryFor)

	d.runDue(ctx)
	require.Len(t, removedMax, 2)
	require.Len(t, alerts, 1)
	require.NotContains(t, alerts[0], "private upstream error")
	require.Len(t, removedTG, 1)

	var (
		state              string
		attempts, runCount int
	)

	err = pool.QueryRow(ctx, `
		select state, attempts, (select count(*) from runs where snapshot ->> 'cleanup_obligation_id' = $1::uuid::text)
		from delete_obligations where id = $1
	`, maxID).Scan(&state, &attempts, &runCount)
	require.NoError(t, err)
	require.Equal(t, "failed", state)
	require.Equal(t, 2, attempts)
	require.Equal(t, 2, runCount)

	var unchanged time.Time

	require.NoError(
		t,
		pool.QueryRow(ctx, "select finished_at from runs where id = $1 and state = 'failed'", firstRunID).
			Scan(&unchanged),
	)
	require.True(t, unchanged.Equal(firstFinished))
	require.NoError(
		t,
		pool.QueryRow(ctx, "select state from delete_obligations where id = $1", tgID).
			Scan(&state),
	)
	require.Equal(t, "done", state)
}

func runCleanupAtStartup(t *testing.T, d *Deleter, ready func() bool) {
	t.Helper()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		d.Run(ctx)
	}()

	defer func() {
		cancel()
		<-done
	}()

	require.Eventually(t, ready, 5*time.Second, 20*time.Millisecond)
}
