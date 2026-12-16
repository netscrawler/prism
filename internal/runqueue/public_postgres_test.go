package runqueue

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresPublicRunAdmissionAndInterruption(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 1, 100, 8*time.Minute, time.Minute)
	log := slog.New(slog.DiscardHandler)
	executor := NewExecutor(queue, pool.Config().ConnConfig, time.Second, log)
	ctx := t.Context()
	require.NoError(
		t,
		executor.Start(ctx, nil, func(ctx context.Context) { <-ctx.Done() }),
	)
	t.Cleanup(func() { stopExecutorTest(t, executor) })
	require.True(t, executor.Ready())

	report := models.Report{ID: uuid.New(), Name: "public", Revision: 1}
	admit := func(context.Context, *sqlcgen.Queries) error { return nil }

	var handled int

	handle := func(context.Context, sqlcgen.Run) Result {
		handled++

		return Result{State: "succeeded"}
	}

	for _, state := range []string{"queued", "running"} {
		id := uuid.New()
		_, err := pool.Exec(ctx, `insert into runs(id, kind, state, created_at)
			values ($1, 'test', $2, now() - interval '1 hour')`, id, state)
		require.NoError(t, err)
		require.ErrorIs(
			t,
			executor.Public(ctx, report, admit, handle),
			ErrQueueFull,
		)

		_, err = pool.Exec(ctx, `delete from runs where id=$1`, id)
		require.NoError(t, err)
	}

	require.Zero(t, handled)
	require.NoError(t, executor.Public(ctx, report, admit, handle))

	var duration float64

	require.NoError(
		t,
		pool.QueryRow(ctx, `select extract(epoch from deadline_at-started_at)::float8
		from runs where kind = 'public'`).
			Scan(&duration),
	)
	require.InDelta(t, 300.0, duration, 0.001)

	queue.runTimeout = 100 * time.Millisecond
	handle = func(ctx context.Context, _ sqlcgen.Run) Result {
		<-ctx.Done()

		return Result{State: "succeeded"}
	}
	require.ErrorIs(
		t,
		executor.Public(ctx, report, admit, handle),
		ErrRunTimeout,
	)

	request, cancel := context.WithCancel(ctx)
	defer cancel()

	queue.runTimeout = time.Minute

	require.ErrorIs(
		t,
		executor.Public(
			request,
			report,
			admit,
			func(_ context.Context, _ sqlcgen.Run) Result {
				cancel()

				return Result{State: "succeeded"}
			},
		),
		ErrExecutorUnavailable,
	)

	var interrupted int

	require.NoError(
		t,
		pool.QueryRow(ctx, `select count(*) from runs where kind='public' and state='interrupted'
		and error_code in ('run_timeout', 'process_interrupted')`).
			Scan(&interrupted),
	)
	require.Equal(t, 2, interrupted)
}
