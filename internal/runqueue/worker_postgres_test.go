package runqueue

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresWorkerTransitionsAreGuarded(t *testing.T) {
	t.Parallel()

	const queueTimeout = 10 * time.Minute

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 100, time.Minute, queueTimeout)
	ctx := t.Context()
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	expired, fresh, running := uuid.New(), uuid.New(), uuid.New()
	expiredCron, reportID := uuid.New(), uuid.New()

	_, err := pool.Exec(ctx, `
		insert into runs (id,kind,state,created_at) values
		    ($1,'test','queued',$4), ($2,'test','queued',$5), ($3,'test','running',$4)
	`, expired, fresh, running, now.Add(-queueTimeout), now.Add(-queueTimeout+time.Second))
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into runs (id,kind,state,created_at,report_id,report_name)
		values ($1,'cron','queued',$2,$3,'orders')
	`, expiredCron, now.Add(-queueTimeout), reportID)
	require.NoError(t, err)

	var published []models.Run

	queue.SetSystemRunReporter(func(ctx context.Context, run models.Run) {
		var state string

		require.NoError(
			t,
			pool.QueryRow(ctx, "select state from runs where id=$1", run.ID).
				Scan(&state),
		)
		require.Equal(t, "failed", state)

		published = append(published, run)
	})
	require.NoError(t, queue.expire(ctx, now))
	require.NoError(t, queue.expire(ctx, now))
	require.Len(t, published, 1)
	require.Equal(t, expiredCron, published[0].ID)
	require.Equal(t, reportID, published[0].ReportID)
	require.Equal(t, "queue_timeout", published[0].ErrorCode)
	require.True(t, published[0].StartedAt.IsZero())

	runningRun := sqlcgen.Run{ID: pgtype.UUID{Bytes: running, Valid: true}}
	require.NoError(
		t,
		queue.finish(
			ctx,
			runningRun,
			now,
			&Result{State: "succeeded", DataHash: "hash"},
		),
	)
	require.ErrorIs(
		t,
		queue.finish(ctx, runningRun, now.Add(time.Second), &Result{
			State:        "interrupted",
			ErrorCode:    "run_timeout",
			ErrorMessage: "timeout",
		}),
		errRunNotRunning,
	)

	var (
		state, hash string
		code        *string
		finished    pgtype.Timestamptz
	)

	err = pool.QueryRow(ctx, "select state,error_code,finished_at from runs where id=$1", expired).
		Scan(&state, &code, &finished)
	require.NoError(t, err)
	require.Equal(t, "failed", state)
	require.NotNil(t, code)
	require.Equal(t, "queue_timeout", *code)
	require.True(t, finished.Time.Equal(now))

	err = pool.QueryRow(ctx, "select state,finished_at from runs where id=$1", fresh).
		Scan(&state, &finished)
	require.NoError(t, err)
	require.Equal(t, "queued", state)
	require.False(t, finished.Valid)

	err = pool.QueryRow(ctx, "select state,error_code,finished_at,data_hash from runs where id=$1", running).
		Scan(&state, &code, &finished, &hash)
	require.NoError(t, err)
	require.Equal(t, "succeeded", state)
	require.Nil(t, code)
	require.True(t, finished.Time.Equal(now))
	require.Equal(t, "hash", hash)
}

func TestPostgresWorkerUpdatesDedupOnlyAfterProductionSuccess(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 10, time.Minute, time.Minute)
	ctx := t.Context()
	report := uuid.New()
	_, err := pool.Exec(
		ctx,
		"insert into reports (id,name,dsl) values ($1,'orders','{}')",
		report,
	)
	require.NoError(t, err)

	q := sqlcgen.New(pool)
	initial, err := q.LastReportRunSuccessHash(ctx, "orders")
	require.NoError(t, err)
	require.Nil(t, initial)

	for _, tc := range []struct {
		kind, state, hash, wantHash string
	}{
		{"cron", "succeeded", "original", "original"},
		{"web", "succeeded", "web", "original"},
		{"test", "succeeded", "test", "original"},
		{"manual", "failed", "failed", "original"},
		{"cron", "partial", "partial", "original"},
		{"manual", "succeeded", "updated", "updated"},
	} {
		id := uuid.New()

		_, insertErr := pool.Exec(
			ctx,
			`insert into runs (id,kind,state,report_id)
			values ($1,$2,'running',$3)`,
			id,
			tc.kind,
			report,
		)
		require.NoError(t, insertErr)

		result := Result{State: tc.state, DataHash: tc.hash}
		if tc.state != "succeeded" {
			result.ErrorCode, result.ErrorMessage = "delivery_failed", "delivery failed"
		}

		require.NoError(
			t,
			queue.finish(
				ctx,
				sqlcgen.Run{
					ID:   pgtype.UUID{Bytes: id, Valid: true},
					Kind: tc.kind,
				},
				time.Now(),
				&result,
			),
		)

		hash, hashErr := q.LastReportRunSuccessHash(ctx, "orders")
		require.NoError(t, hashErr)
		require.Equal(t, &tc.wantHash, hash, tc.kind+"/"+tc.state)
	}

	_, err = pool.Exec(ctx, "delete from runs where report_id=$1", report)
	require.NoError(t, err)

	hash, err := q.LastReportRunSuccessHash(ctx, "orders")
	require.NoError(t, err)
	require.Equal(t, new("updated"), hash)
}

func prepareHandler(handle Handler) PrepareHandler {
	return func(context.Context, *sqlcgen.Queries, sqlcgen.Run) Preparation {
		return Preparation{Handle: handle}
	}
}

func TestPostgresWorkerCommitsRejectionBeforeNotification(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 1, 10, time.Minute, time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	id := uuid.New()
	_, err := pool.Exec(
		ctx,
		"insert into runs (id,kind,state) values ($1,'test','queued')",
		id,
	)
	require.NoError(t, err)

	// Другое соединение видит только зафиксированные изменения.
	state := func() string {
		var value string

		require.NoError(
			t,
			pool.QueryRow(ctx, "select state from runs where id=$1", id).
				Scan(&value),
		)

		return value
	}

	prepare := func(_ context.Context, _ *sqlcgen.Queries, row sqlcgen.Run) Preparation {
		require.Equal(t, "running", row.State)
		require.Equal(t, "queued", state())

		return Preparation{Failure: &Result{
			State:        "cancelled",
			ErrorCode:    "report_unavailable",
			ErrorMessage: "Отчёт больше недоступен.",
			AfterCommit: func(context.Context, time.Time, Result) {
				require.Equal(t, "cancelled", state())
				cancel()
			},
		}}
	}

	queue.work(ctx, ctx, nil, prepare, slog.New(slog.DiscardHandler))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
}

func TestPostgresWorkersDrainClaimedRunsAndFreeSlot(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 100, time.Minute, 10*time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	var ids []uuid.UUID

	for range 3 {
		require.NoError(
			t,
			db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
				id, err := queue.Enqueue(ctx, tx, sqlcgen.Run{Kind: "test"})

				ids = append(ids, id)

				return err
			}),
		)
	}

	claims, stopClaims := context.WithCancel(ctx)
	defer stopClaims()

	started := make(chan uuid.UUID, 3)
	release := make(chan struct{}, 3)
	done := make(chan struct{})

	go func() {
		defer close(done)

		queue.Work(
			claims,
			ctx,
			pool.Config().ConnConfig,
			prepareHandler(func(ctx context.Context, run sqlcgen.Run) Result {
				started <- uuid.UUID(run.ID.Bytes)

				select {
				case <-ctx.Done():
				case <-release:
				}

				return Result{State: "succeeded"}
			}),
			slog.New(slog.DiscardHandler),
		)
	}()

	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("воркеры не остановились")
		}
	})

	next := func() uuid.UUID {
		t.Helper()

		select {
		case id := <-started:
			return id
		case <-ctx.Done():
			t.Fatal("исполнение не началось")

			return uuid.Nil
		}
	}

	require.ElementsMatch(t, ids[:2], []uuid.UUID{next(), next()})

	var state string

	err := pool.QueryRow(ctx, "select state from runs where id=$1", ids[2]).
		Scan(&state)
	require.NoError(t, err)
	require.Equal(t, "queued", state)

	release <- struct{}{}

	require.Equal(t, ids[2], next())
	stopClaims()

	release <- struct{}{}

	release <- struct{}{}

	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("воркеры не завершили выполняющиеся запуски")
	}

	var succeeded int

	err = pool.QueryRow(ctx, "select count(*) from runs where state='succeeded'").
		Scan(&succeeded)
	require.NoError(t, err)
	require.Equal(t, 3, succeeded)
}

func TestPostgresRunListenerWakesOnEmptyNotification(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	wake := make(chan struct{}, 1)
	done := make(chan error, 1)

	go func() { done <- subscribeRuns(ctx, pool.Config().ConnConfig, wake) }()

	select {
	case <-wake:
	case <-ctx.Done():
		t.Fatal("нет сигнала после подписки")
	}

	require.NoError(t, sqlcgen.New(pool).NotifyRunQueued(ctx))

	select {
	case <-wake:
	case <-ctx.Done():
		t.Fatal("нет сигнала после notify")
	}

	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
}
