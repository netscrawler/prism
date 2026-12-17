package runqueue

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPostgresLiveViewReplacesQueuedAndPreservesCurrentOnOverflow(
	t *testing.T,
) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 1, time.Minute, time.Minute)
	oneSlot := New(pool, 1, 1, time.Minute, time.Minute)
	ctx := t.Context()
	run := testViewRun()
	viewer := run

	viewer.AuthorID = testViewRun().AuthorID

	_, err := acceptTestView(ctx, pool, oneSlot, run, "first")
	require.ErrorIs(t, err, ErrQueueFull)

	view, err := acceptTestView(ctx, pool, queue, run, "first")
	require.NoError(t, err)

	shared, err := acceptTestView(ctx, pool, queue, viewer, "first")
	require.NoError(t, err)
	require.Equal(
		t,
		ViewAdmission{Refreshing: true, PendingRun: view.RunID},
		shared,
	)

	_, err = acceptTestView(ctx, pool, queue, viewer, "second")
	require.ErrorIs(t, err, ErrQueueFull)

	replacement, err := acceptTestView(ctx, pool, queue, run, "second")
	require.NoError(t, err)
	require.NotEqual(t, view.RunID, replacement.RunID)

	var state, code string

	require.NoError(
		t,
		pool.QueryRow(ctx, "select state,error_code from runs where id=$1", view.RunID).
			Scan(&state, &code),
	)
	require.Equal(t, string(models.RunStatusCancelled), state)
	require.Equal(t, viewSupersededCode, code)

	running, err := queue.Claim(ctx, time.Now)
	require.NoError(t, err)
	require.Equal(t, replacement.RunID, uuid.UUID(running.ID.Bytes))

	require.NoError(t, db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		_, enqueueErr := queue.Enqueue(
			ctx,
			tx,
			sqlcgen.Run{Kind: "cron", ReportID: run.ReportID},
		)

		return enqueueErr
	}))

	// 429 допускает commit вызывающего и не фиксирует отмену прежнего view.
	require.NoError(t, db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		_, enqueueErr := queue.EnqueueView(
			ctx,
			tx,
			run,
			ViewFilter{NodeID: "last", TTL: time.Minute},
		)
		require.ErrorIs(t, enqueueErr, ErrQueueFull)

		return nil
	}))

	requested, err := sqlcgen.New(pool).ViewCancelRequested(ctx, running.ID)
	require.NoError(t, err)
	require.False(t, requested)
}

func TestPostgresLiveViewCancelsRunningBeforeClaimingReplacement(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 4, 10, time.Minute, time.Minute)
	admission := New(pool, 4, 10, time.Minute, time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)

	defer cancel()

	run := testViewRun()
	view, err := acceptTestView(ctx, pool, queue, run, "first")
	require.NoError(t, err)

	running, err := queue.Claim(ctx, time.Now)
	require.NoError(t, err)
	require.Equal(t, view.RunID, uuid.UUID(running.ID.Bytes))

	started := make(chan struct{})
	observed := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	releaseWorker := sync.OnceFunc(func() { close(release) })

	defer releaseWorker()

	go func() {
		_, executeErr := queue.execute(
			ctx,
			running,
			func(runCtx context.Context, _ sqlcgen.Run) Result {
				close(started)
				<-runCtx.Done()
				close(observed)
				<-release

				return Result{State: "succeeded", View: &ViewResult{}}
			},
			slog.New(slog.DiscardHandler),
		)

		done <- executeErr
	}()

	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("view не начал исполнение")
	}

	replacement, err := acceptTestView(ctx, pool, admission, run, "second")
	require.NoError(t, err)
	require.NotEqual(t, view.RunID, replacement.RunID)

	select {
	case <-observed:
	case <-ctx.Done():
		t.Fatal("исполнитель не получил отмену")
	}

	_, err = queue.Claim(ctx, time.Now)
	require.ErrorIs(t, err, pgx.ErrNoRows)

	viewer := run

	viewer.AuthorID = testViewRun().AuthorID

	otherView, err := acceptTestView(ctx, pool, admission, viewer, "first")
	require.NoError(t, err)
	require.NotEqual(
		t,
		uuid.Nil,
		otherView.RunID,
		"отменённый ключ не склеивается",
	)

	second, err := queue.Claim(ctx, time.Now)
	require.NoError(t, err)
	require.Equal(t, otherView.RunID, uuid.UUID(second.ID.Bytes))

	require.NoError(t, db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		_, enqueueErr := queue.Enqueue(
			ctx,
			tx,
			sqlcgen.Run{Kind: "cron", ReportID: run.ReportID},
		)

		return enqueueErr
	}))

	cron, err := queue.Claim(ctx, time.Now)
	require.NoError(t, err)
	require.Equal(t, string(models.RunKindCron), cron.Kind)

	releaseWorker()

	select {
	case executeErr := <-done:
		require.NoError(t, executeErr)
	case <-ctx.Done():
		t.Fatal("отменённый view не завершился")
	}

	var state, code, cached string

	require.NoError(t, pool.QueryRow(ctx, `
		select r.state,r.error_code,l.state from runs r join live_results l on l.run_id=r.id where r.id=$1
	`, view.RunID).Scan(&state, &code, &cached))
	require.Equal(t, string(models.RunStatusCancelled), state)
	require.Equal(t, viewSupersededCode, code)
	require.Equal(t, "failed", cached)

	next, err := queue.Claim(ctx, time.Now)
	require.NoError(t, err)
	require.Equal(t, replacement.RunID, uuid.UUID(next.ID.Bytes))
}

func TestPostgresLiveViewFinalizerRejectsSupersededSuccess(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 10, time.Minute, time.Minute)
	ctx := t.Context()
	run := testViewRun()
	first, err := acceptTestView(ctx, pool, queue, run, "first")
	require.NoError(t, err)

	running, err := queue.Claim(ctx, time.Now)
	require.NoError(t, err)
	require.Equal(t, first.RunID, uuid.UUID(running.ID.Bytes))

	_, err = acceptTestView(ctx, pool, queue, run, "second")
	require.NoError(t, err)

	result := Result{State: "succeeded", View: &ViewResult{}}
	require.NoError(t, queue.finish(ctx, running, time.Now(), &result))
	require.Equal(t, viewSupersededCode, result.ErrorCode)
	require.Equal(t, string(models.RunStatusCancelled), result.State)

	_, found, err := queue.LookupView(
		ctx,
		sqlcgen.New(pool),
		run,
		ViewFilter{NodeID: "first", TTL: time.Minute},
	)
	require.NoError(t, err)
	require.False(t, found)
}

func testViewRun() sqlcgen.Run {
	return sqlcgen.Run{
		ReportID:       pgtype.UUID{Bytes: uuid.New(), Valid: true},
		ReportRevision: new(int64(1)),
		AuthorID:       pgtype.UUID{Bytes: uuid.New(), Valid: true},
	}
}

func acceptTestView(
	ctx context.Context,
	pool *pgxpool.Pool,
	queue *Queue,
	run sqlcgen.Run,
	nodeID string,
) (ViewAdmission, error) {
	var reply ViewAdmission

	err := db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		var err error

		reply, err = queue.EnqueueView(
			ctx,
			tx,
			run,
			ViewFilter{NodeID: nodeID, TTL: time.Minute},
		)

		return err
	})

	return reply, err
}
