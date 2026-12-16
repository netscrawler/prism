package runqueue

import (
	"context"
	"errors"
	"testing"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresClaimGuardsCapacityAndViewQuota(t *testing.T) {
	t.Parallel()

	const (
		concurrency  = 2
		queueSize    = 100
		runTimeout   = 5 * time.Minute
		queueTimeout = 10 * time.Minute
	)

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, concurrency, queueSize, runTimeout, queueTimeout)
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	timer := func() time.Time { return now }
	expiredID, firstViewID, secondViewID, cronID := uuid.New(), uuid.UUID{
		1,
	}, uuid.UUID{
		2,
	}, uuid.New()
	reportID := uuid.New()

	_, err := pool.Exec(t.Context(), `
		insert into runs (id,kind,state,created_at,report_id) values
		    ($1,'test','queued',$5,null),
		    ($2,'view','queued',$6,null),
		    ($3,'view','queued',$6,null),
		    ($4,'cron','queued',$7,$8)
	`, expiredID, firstViewID, secondViewID, cronID, now.Add(-queueTimeout),
		now.Add(-2*time.Minute), now.Add(-time.Minute), reportID)
	require.NoError(t, err)

	type result struct {
		run sqlcgen.Run
		err error
	}

	const workers = 4

	start := make(chan struct{})
	results := make(chan result, workers)

	for range workers {
		go func() {
			<-start

			run, claimErr := queue.Claim(t.Context(), timer)
			results <- result{run, claimErr}
		}()
	}

	close(start)

	var started []uuid.UUID

	for range workers {
		claimed := <-results
		if errors.Is(claimed.err, pgx.ErrNoRows) {
			continue
		}

		require.NoError(t, claimed.err)
		require.Equal(t, "running", claimed.run.State)
		require.True(t, claimed.run.StartedAt.Time.Equal(now))
		require.True(t, claimed.run.DeadlineAt.Time.Equal(now.Add(runTimeout)))

		started = append(started, uuid.UUID(claimed.run.ID.Bytes))
	}

	require.ElementsMatch(t, []uuid.UUID{firstViewID, cronID}, started)

	_, err = pool.Exec(
		t.Context(),
		"update runs set state = 'succeeded' where state = 'running'",
	)
	require.NoError(t, err)

	singleSlot := New(pool, 1, queueSize, runTimeout, queueTimeout)

	_, err = singleSlot.Claim(t.Context(), timer)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}

func TestPostgresPreviewUsesSeparateAuthorSlot(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 10, time.Minute, time.Minute)
	author, other := uuid.New(), uuid.New()
	report := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	for _, id := range []uuid.UUID{author, other} {
		_, err := pool.Exec(t.Context(), `
			insert into accounts(id,login,display_name,source,role,password_hash)
			values ($1,$2,'test','local','editor','unused')
		`, id, id.String())
		require.NoError(t, err)
	}

	enqueue := func(kind string, authorID uuid.UUID, reportID pgtype.UUID) error {
		return db.ExecTx(t.Context(), pool, func(q *sqlcgen.Queries) error {
			_, err := queue.Enqueue(t.Context(), q, sqlcgen.Run{
				Kind: kind, ReportID: reportID,
				AuthorID: pgtype.UUID{Bytes: authorID, Valid: true},
			})

			return err
		})
	}

	require.NoError(t, enqueue("web", author, report))
	require.NoError(t, enqueue("preview", author, pgtype.UUID{}))
	require.ErrorIs(t, enqueue("preview", author, pgtype.UUID{}), ErrAuthorBusy)
	require.NoError(t, enqueue("preview", other, pgtype.UUID{}))

	_, err := pool.Exec(
		t.Context(),
		"update runs set state = 'succeeded' where kind = 'preview'",
	)
	require.NoError(t, err)
	require.NoError(t, enqueue("preview", author, pgtype.UUID{}))
}

func TestPostgresEnqueueBusyLeavesTransactionUsable(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 100, 5*time.Minute, 10*time.Minute)
	ctx := t.Context()
	reportID := uuid.New()
	run := sqlcgen.Run{
		Kind: "cron", ReportID: pgtype.UUID{Bytes: reportID, Valid: true},
		State: "succeeded", ID: pgtype.UUID{Bytes: uuid.New(), Valid: true},
		FinishedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}

	listener, err := pool.Acquire(ctx)
	require.NoError(t, err)
	t.Cleanup(listener.Release)

	_, err = listener.Exec(ctx, "listen runs")
	require.NoError(t, err)

	var queuedID uuid.UUID

	err = db.ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		var enqueueErr error

		queuedID, enqueueErr = queue.Enqueue(ctx, q, run)

		return enqueueErr
	})
	require.NoError(t, err)
	require.NotEqual(t, uuid.UUID(run.ID.Bytes), queuedID)

	notifyCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	notification, err := listener.Conn().WaitForNotification(notifyCtx)
	require.NoError(t, err)
	require.Equal(t, "runs", notification.Channel)

	var (
		state      string
		finishedAt pgtype.Timestamptz
	)

	err = pool.QueryRow(ctx, "select state, finished_at from runs where id=$1", queuedID).
		Scan(&state, &finishedAt)
	require.NoError(t, err)
	require.Equal(t, "queued", state)
	require.False(t, finishedAt.Valid)

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, enqueueErr := queue.Enqueue(ctx, sqlcgen.New(tx), run)
		if !errors.Is(enqueueErr, ErrBusy) {
			return enqueueErr
		}

		_, insertErr := tx.Exec(ctx, `
			insert into runs (id,kind,state,report_id,skip_reason)
			values ($1,'cron','skipped',$2,'busy')
		`, uuid.New(), reportID)

		return insertErr
	})
	require.NoError(t, err)

	var skipped int

	err = pool.QueryRow(ctx, "select count(*) from runs where skip_reason='busy'").
		Scan(&skipped)
	require.NoError(t, err)
	require.Equal(t, 1, skipped)
}
