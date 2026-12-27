package runqueue

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"prism/internal/artifact"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresExecutorOwnsLeaseAndRecoversRuns(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	log := slog.New(slog.DiscardHandler)
	queue := New(pool, 1, 100, 5*time.Minute, 10*time.Minute)
	cfg := pool.Config().ConnConfig
	ctx := t.Context()

	staleID, queuedID := uuid.New(), uuid.New()
	staleCron, reportID := uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `
		insert into runs (id,kind,state) values ($1,'test','running'),($2,'test','queued')
	`, staleID, queuedID)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into runs (id,kind,state,report_id,report_name)
		values ($1,'cron','running',$2,'orders')
	`, staleCron, reportID)
	require.NoError(t, err)

	insertDeliveryRecoveryFixture(t, pool, staleID)

	started := make(chan uuid.UUID, 1)
	rendered := make(chan error, 1)
	cancelled := make(chan struct{})
	schedulerStarted := make(chan struct{})
	schedulerStopped := make(chan struct{})
	owner := NewExecutor(queue, cfg, time.Second, log)
	storage := artifact.NewStore(pool, t.TempDir(), 1024)
	require.NoError(t, storage.Prepare())
	owner.SetArtifactStorage(storage, time.Hour)

	activated := 0
	activate := func(context.Context) error {
		activated++

		return nil
	}
	synced := make(chan struct{})
	owner.SetDeliveryStartup(activate, func(context.Context) { close(synced) })

	staleWork := filepath.Join(storage.Workdir(), staleID.String())
	require.NoError(t, os.MkdirAll(staleWork, 0o700))
	require.NoError(t, storage.Publish(
		ctx,
		staleID,
		[]pipeline.Artifact{{Bytes: []byte("old")}},
		time.Now().Add(-time.Hour),
	))

	var published []models.Run

	queue.SetSystemRunReporter(func(ctx context.Context, run models.Run) {
		require.False(t, owner.Ready())

		var state string

		require.NoError(
			t,
			pool.QueryRow(ctx, "select state from runs where id=$1", run.ID).
				Scan(&state),
		)
		require.Equal(t, "interrupted", state)

		published = append(published, run)
	})
	t.Cleanup(func() { stopExecutorTest(t, owner) })
	require.NoError(
		t,
		owner.Start(
			ctx,
			prepareHandler(func(ctx context.Context, job sqlcgen.Run) Result {
				select {
				case <-synced:
				default:
					t.Error("job claimed before chat reconciliation")
				}

				started <- uuid.UUID(job.ID.Bytes)

				rendered <- storage.Publish(
					ctx, uuid.UUID(job.ID.Bytes), []pipeline.Artifact{{Bytes: []byte("ok")}},
					time.Now().Add(-time.Hour),
				)

				<-ctx.Done()
				close(cancelled)

				return Result{State: "succeeded"}
			}),
			func(ctx context.Context) {
				close(schedulerStarted)
				<-ctx.Done()
				close(schedulerStopped)
			},
		),
	)

	require.True(t, owner.Ready())
	require.NoDirExists(t, staleWork)

	var validExpiry bool

	require.NoError(t, pool.QueryRow(ctx, `
		select a.expires_at = r.finished_at + interval '1 hour'
		from artifacts a join runs r on r.id = a.run_id
		where r.id = $1
	`, staleID).Scan(&validExpiry))
	require.True(t, validExpiry)
	require.Len(t, published, 1)
	require.Equal(t, staleCron, published[0].ID)
	require.Equal(t, reportID, published[0].ReportID)
	require.Equal(t, "process_restarted", published[0].ErrorCode)
	require.Eventually(t, func() bool {
		select {
		case <-schedulerStarted:
			return true
		default:
			return false
		}
	}, 3*time.Second, 10*time.Millisecond)

	select {
	case id := <-started:
		require.Equal(t, queuedID, id)
	case <-time.After(5 * time.Second):
		t.Fatal("queued job was not resumed")
	}

	require.NoError(t, <-rendered)

	var state, code string

	err = pool.QueryRow(ctx, "select state,error_code from runs where id=$1", staleID).
		Scan(&state, &code)
	require.NoError(t, err)
	require.Equal(t, "interrupted", state)
	require.Equal(t, "process_restarted", code)
	assertDeliveryRecovered(t, pool, staleID)

	second := NewExecutor(queue, cfg, time.Second, log)
	second.SetArtifactStorage(storage, time.Hour)
	second.SetDeliveryStartup(activate, nil)
	t.Cleanup(func() { stopExecutorTest(t, second) })

	activeWork := filepath.Join(storage.Workdir(), queuedID.String())
	require.NoError(t, os.MkdirAll(activeWork, 0o700))

	secondStarted := make(chan struct{}, 1)
	require.NoError(
		t,
		second.Start(
			ctx,
			prepareHandler(func(context.Context, sqlcgen.Run) Result {
				secondStarted <- struct{}{}

				return Result{State: "succeeded"}
			}),
			func(context.Context) { secondStarted <- struct{}{} },
		),
	)
	require.False(t, second.Ready())
	require.Equal(t, 1, activated)
	require.Empty(t, secondStarted)
	require.True(t, owner.OwnsLease(ctx, sqlcgen.New(pool)))
	require.False(t, second.OwnsLease(ctx, sqlcgen.New(pool)))
	require.DirExists(t, activeWork)

	require.NoError(t, os.MkdirAll(staleWork, 0o700))

	_, err = storage.Cleanup(ctx)
	require.NoError(t, err)
	require.NoDirExists(t, staleWork)
	require.DirExists(t, activeWork)

	insertDeliveryRecoveryFixture(t, pool, queuedID)

	var terminated bool

	err = pool.QueryRow(ctx, `
		select pg_terminate_backend(pid) from pg_locks
		where locktype='advisory' and classid=1381322323 and objid=3
		  and objsubid=2 and granted and database=(select oid from pg_database where datname=current_database())
	`).Scan(&terminated)
	require.NoError(t, err)
	require.True(t, terminated)

	lostLease := context.WithoutCancel(owner.runContext)
	require.Eventually(t, func() bool {
		return errors.Is(
			CheckLease(lostLease, sqlcgen.New(pool)),
			ErrExecutorUnavailable,
		)
	}, 3*time.Second, 10*time.Millisecond)

	require.False(t, owner.OwnsLease(ctx, sqlcgen.New(pool)))

	_, err = queue.Claim(lostLease, time.Now)
	require.ErrorIs(t, err, ErrExecutorUnavailable)

	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("run was not interrupted after losing the lease")
	}

	require.Eventually(t, func() bool {
		select {
		case <-schedulerStopped:
			return !owner.Ready()
		default:
			return false
		}
	}, 3*time.Second, 10*time.Millisecond)
	stopExecutorTest(t, owner)

	err = pool.QueryRow(ctx, "select state,error_code from runs where id=$1", queuedID).
		Scan(&state, &code)
	require.NoError(t, err)
	require.Equal(t, "interrupted", state)
	require.Equal(t, "process_interrupted", code)
	assertDeliveryRecovered(t, pool, queuedID)
	require.NoError(t, pool.QueryRow(ctx, `
		select a.expires_at = r.finished_at + interval '1 hour'
		from artifacts a join runs r on r.id = a.run_id
		where r.id = $1
	`, queuedID).Scan(&validExpiry))
	require.True(t, validExpiry)
}

func insertDeliveryRecoveryFixture(
	t *testing.T, pool sqlcgen.DBTX, runID uuid.UUID,
) {
	t.Helper()

	_, err := pool.Exec(t.Context(), `
		insert into delivery_intents (id, run_id, target, artifact_ids, state, external_ids)
		values ($1, $3, '{}', '{}', 'pending', null),
		       ($2, $3, '{}', '{}', 'sent', '["17"]')
	`, uuid.New(), uuid.New(), runID)
	require.NoError(t, err)
}

func assertDeliveryRecovered(
	t *testing.T, pool sqlcgen.DBTX, runID uuid.UUID,
) {
	t.Helper()

	var pending, unknown, sent int

	require.NoError(t, pool.QueryRow(t.Context(), `
		select count(*) filter (where state = 'pending'),
		       count(*) filter (where state = 'unknown' and error_code = 'delivery_unknown'),
		       count(*) filter (where state = 'sent' and external_ids = '["17"]')
		from delivery_intents where run_id = $1
	`, runID).Scan(&pending, &unknown, &sent))
	require.Zero(t, pending)
	require.Equal(t, 1, unknown)
	require.Equal(t, 1, sent)
}

func TestPostgresExecutorKeepsLeaseDuringGracefulStop(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	log := slog.New(slog.DiscardHandler)
	queue := New(pool, 1, 100, 5*time.Minute, 10*time.Minute)
	cfg := pool.Config().ConnConfig
	ctx := t.Context()
	activeID := uuid.New()
	_, err := pool.Exec(
		ctx,
		"insert into runs (id,kind,state) values ($1,'test','queued')",
		activeID,
	)
	require.NoError(t, err)

	active := make(chan context.Context, 1)
	release := make(chan struct{})
	schedulerStopped := make(chan struct{})
	owner := NewExecutor(queue, cfg, 5*time.Second, log)
	t.Cleanup(func() { stopExecutorTest(t, owner) })

	require.NoError(
		t,
		owner.Start(
			ctx,
			prepareHandler(func(ctx context.Context, _ sqlcgen.Run) Result {
				active <- ctx

				select {
				case <-ctx.Done():
				case <-release:
				}

				return Result{State: "succeeded"}
			}),
			func(ctx context.Context) {
				<-ctx.Done()
				close(schedulerStopped)
			},
		),
	)

	var runCtx context.Context

	select {
	case runCtx = <-active:
	case <-time.After(5 * time.Second):
		t.Fatal("job was not started")
	}

	stop := make(chan error, 1)

	go func() { stop <- owner.Stop(ctx) }()

	select {
	case <-schedulerStopped:
	case <-time.After(3 * time.Second):
		t.Fatal("scheduler did not stop on shutdown")
	}

	require.False(t, owner.Ready())
	require.NoError(t, runCtx.Err())

	contender := NewExecutor(queue, cfg, time.Second, log)
	require.NoError(t, contender.Start(ctx, nil, nil))
	t.Cleanup(func() { stopExecutorTest(t, contender) })
	require.False(t, contender.Ready())

	close(release)

	select {
	case stopErr := <-stop:
		require.NoError(t, stopErr)
	case <-time.After(5 * time.Second):
		t.Fatal("graceful stop did not finish")
	}

	var state string

	err = pool.QueryRow(ctx, "select state from runs where id=$1", activeID).
		Scan(&state)
	require.NoError(t, err)
	require.Equal(t, "succeeded", state)

	next := NewExecutor(queue, cfg, time.Second, log)
	require.NoError(
		t,
		next.Start(ctx, nil, func(ctx context.Context) { <-ctx.Done() }),
	)
	t.Cleanup(func() { stopExecutorTest(t, next) })
	require.True(t, next.Ready())
}

func stopExecutorTest(t *testing.T, executor *Executor) {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.WithoutCancel(t.Context()),
		7*time.Second,
	)
	defer cancel()

	require.NoError(t, executor.Stop(ctx))
}
