package runqueue

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestWorkerInterruptsAfterLosingLeaseDuringHandler(t *testing.T) {
	t.Parallel()

	const pid = int64(17)

	pool := newQueueMock(t)
	queue := New(pool, 2, 100, time.Minute, 10*time.Minute)
	run := sqlcgen.Run{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true},
		DeadlineAt: pgtype.Timestamptz{
			Time:  time.Now().Add(time.Minute),
			Valid: true,
		},
	}

	for _, held := range []bool{true, false} {
		pool.ExpectQuery("select exists").WithArgs(pid).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(held))
	}

	pool.ExpectBegin()
	pool.ExpectExec("update runs set state").
		WithArgs("interrupted", pgxmock.AnyArg(), "process_interrupted", pgxmock.AnyArg(), "", "", run.ID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec("update delivery_intents").
		WithArgs(run.ID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec("insert into run_node_telemetry").
		WithArgs(run.ID, pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	var lost, notified bool

	ctx := context.WithValue(t.Context(), leaseKey{}, runLease{
		pid: pid, lost: func() { lost = true },
	})
	nodes := []models.RunNodeTelemetry{{NodeID: "render"}}
	result, err := queue.execute(
		ctx, run, func(context.Context, sqlcgen.Run) Result {
			return Result{
				State:    "succeeded",
				Nodes:    nodes,
				DataHash: "late",
				AfterCommit: func(_ context.Context, _ time.Time, result Result) {
					require.Equal(t, "interrupted", result.State)

					notified = true
				},
			}
		}, slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)
	require.True(t, lost)
	require.True(t, notified)
	require.Equal(t, nodes, result.Nodes)
}

func TestWorkerOverridesHandlerResultAfterInterruption(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		cause       error
		code        string
		cancelAfter time.Duration
	}{
		{name: "deadline", cause: context.DeadlineExceeded, code: "run_timeout", cancelAfter: 2 * time.Minute},
		{name: "process", cause: context.Canceled, code: "process_interrupted", cancelAfter: time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				pool := newQueueMock(t)
				queue := New(pool, 2, 100, time.Minute, 10*time.Minute)
				start := time.Now()

				run := sqlcgen.Run{
					ID: pgtype.UUID{Bytes: uuid.New(), Valid: true},
					DeadlineAt: pgtype.Timestamptz{
						Time:  start.Add(time.Minute),
						Valid: true,
					},
				}

				pool.ExpectBegin()
				pool.ExpectExec("update runs set state").
					WithArgs("interrupted", pgxmock.AnyArg(), tc.code, pgxmock.AnyArg(), "", "", run.ID).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
				pool.ExpectExec("update delivery_intents").
					WithArgs(run.ID).
					WillReturnResult(pgxmock.NewResult("UPDATE", 0))
				pool.ExpectCommit()

				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()

				stop := time.AfterFunc(tc.cancelAfter, cancel)
				defer stop.Stop()

				queue.execute(
					ctx,
					run,
					func(ctx context.Context, _ sqlcgen.Run) Result {
						<-ctx.Done()
						require.ErrorIs(t, ctx.Err(), tc.cause)

						return Result{State: "succeeded", DataHash: "late"}
					},
					slog.New(slog.DiscardHandler),
				)
			})
		})
	}
}

func TestWorkerPutsInterruptedInFinalRetryAfterProcessStops(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		pool := newQueueMock(t)
		queue := New(pool, 2, 100, time.Minute, 10*time.Minute)
		run := sqlcgen.Run{ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}}
		finished := time.Now()

		pool.ExpectBegin()
		pool.ExpectQuery("select r.id from reports").WithArgs(run.ID).
			WillReturnError(pgx.ErrNoRows)
		pool.ExpectExec("update runs set state").
			WithArgs("succeeded", pgxmock.AnyArg(), "", "", "", "hash", run.ID).
			WillReturnError(errors.New("transient connection failure"))
		pool.ExpectRollback()
		pool.ExpectBegin()
		pool.ExpectExec("update runs set state").
			WithArgs("interrupted", pgxmock.AnyArg(), "process_interrupted", pgxmock.AnyArg(), "", "", run.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		pool.ExpectExec("update delivery_intents").
			WithArgs(run.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		pool.ExpectCommit()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		stop := time.AfterFunc(pollInterval/2, cancel)
		defer stop.Stop()

		queue.recordResult(
			ctx, run, finished, &Result{State: "succeeded", DataHash: "hash"},
			slog.New(slog.DiscardHandler),
		)
	})
}

func TestWorkerSerializesProductionFinishAndCallback(t *testing.T) {
	t.Parallel()

	pool := newQueueMock(t)
	queue := New(pool, 2, 100, time.Minute, 10*time.Minute)
	reportID := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	cron := sqlcgen.Run{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, Kind: "cron",
		ReportID: reportID, ReportName: new("old-name"),
	}
	manual := sqlcgen.Run{
		ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, Kind: "manual",
		ReportID: reportID, ReportName: new("new-name"),
	}

	for _, run := range []sqlcgen.Run{cron, manual} {
		pool.ExpectBegin()
		pool.ExpectExec("update runs set state").
			WithArgs("succeeded", pgxmock.AnyArg(), "", "", "", "", run.ID).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		pool.ExpectCommit()
	}

	callbackStarted, releaseCallback := make(chan struct{}), make(chan struct{})
	cronDone, manualDone := make(chan error, 1), make(chan error, 1)
	log := slog.New(slog.DiscardHandler)
	ctx := t.Context()

	go func() {
		cronDone <- queue.recordResult(ctx, cron, time.Now(), &Result{
			State: "succeeded",
			AfterCommit: func(context.Context, time.Time, Result) {
				close(callbackStarted)
				<-releaseCallback
			},
		}, log)
	}()

	<-callbackStarted

	manualStarted := make(chan struct{})

	go func() {
		close(manualStarted)

		manualDone <- queue.recordResult(ctx, manual, time.Now(), &Result{State: "succeeded"}, log)
	}()

	<-manualStarted
	time.Sleep(40 * time.Millisecond)

	pending := pool.ExpectationsWereMet()

	close(releaseCallback)

	require.NoError(t, <-cronDone)
	require.NoError(t, <-manualDone)
	require.Error(
		t,
		pending,
		"manual committed before the cron callback completed",
	)
}

func TestSweepExpiresOnInterval(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		const queueTimeout = 10 * time.Minute

		pool := newQueueMock(t)
		queue := New(pool, 2, 100, time.Minute, queueTimeout)

		expires := time.Now().Add(sweepInterval)

		pool.ExpectBegin()
		pool.ExpectQuery("select id, report_id, kind from runs").
			WithArgs(
				pgtype.Timestamptz{
					Time:  expires.Add(-queueTimeout),
					Valid: true,
				},
			).
			WillReturnRows(pgxmock.NewRows([]string{"id", "report_id", "kind"}))
		pool.ExpectCommit()

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go queue.sweep(ctx, slog.New(slog.DiscardHandler))

		time.Sleep(sweepInterval)
		synctest.Wait()
		cancel()
	})
}
