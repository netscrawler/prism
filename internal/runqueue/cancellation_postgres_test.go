package runqueue

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"testing"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/processor/lua"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

type activeLuaContext struct {
	context.Context

	active bool
}

func (p *activeLuaContext) Done() <-chan struct{} {
	// gopher-lua reads Done from its instruction loop.
	if p.Err() == nil {
		p.active = true
	}

	return p.Context.Done()
}

func TestPostgresInterruptedLuaRunsReleaseWorkerSlot(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("counting open descriptors requires /proc/self/fd")
	}

	const runs = 100

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 1, runs, 50*time.Millisecond, time.Minute)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)

	defer cancel()

	enqueue := func(count int) {
		t.Helper()

		require.NoError(
			t,
			db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
				for range count {
					if _, err := queue.Enqueue(
						ctx,
						tx,
						sqlcgen.Run{Kind: "test"},
					); err != nil {
						return err
					}
				}

				return nil
			}),
		)
	}

	type completion struct {
		active bool
		err    error
		result Result
	}

	completed := make(chan completion, 1)
	cleaningUp := make(chan uuid.UUID, 1)
	release := make(chan struct{})
	done := make(chan struct{})
	handled := 0

	handler := func(runCtx context.Context, row sqlcgen.Run) Result {
		handled++

		probe := &activeLuaContext{Context: runCtx}
		_, err := lua.RunTables(probe, `
			local sum = 0
			for i = 1, 20000000 do sum = sum + i end
			return {}
		`, nil, nil)

		if handled == 2 {
			cleaningUp <- uuid.UUID(row.ID.Bytes)

			select {
			case <-release:
			case <-ctx.Done():
			}
		}

		return Result{
			State: "succeeded",
			AfterCommit: func(_ context.Context, _ time.Time, result Result) {
				select {
				case completed <- completion{active: probe.active, err: err, result: result}:
				case <-ctx.Done():
				}
			},
		}
	}

	enqueue(1)

	go func() {
		defer close(done)

		queue.Work(
			ctx,
			ctx,
			pool.Config().ConnConfig,
			prepareHandler(handler),
			slog.New(slog.DiscardHandler),
		)
	}()

	t.Cleanup(func() {
		cancel()

		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("queue workers did not stop")
		}
	})

	checkInterrupted := func() {
		t.Helper()

		select {
		case finished := <-completed:
			require.True(
				t,
				finished.active,
				"the deadline passed before Lua started",
			)
			require.ErrorContains(
				t,
				finished.err,
				context.DeadlineExceeded.Error(),
			)
			require.Equal(t, "interrupted", finished.result.State)
			require.Equal(t, "run_timeout", finished.result.ErrorCode)

		case <-ctx.Done():
			t.Fatal("queue did not persist the interrupted run")
		}
	}

	checkInterrupted()
	enqueue(runs)

	select {
	case id := <-cleaningUp:
		var state string

		err := pool.QueryRow(ctx, "select state from runs where id=$1", id).
			Scan(&state)
		require.NoError(t, err)
		require.Equal(t, "running", state)

		_, err = queue.Claim(ctx, time.Now)
		require.ErrorIs(t, err, pgx.ErrNoRows)
		require.Empty(t, completed)

	case <-ctx.Done():
		t.Fatal("interrupted handler did not reach cleanup")
	}

	fds, err := os.ReadDir("/proc/self/fd")
	require.NoError(t, err)

	initialFDs, initialGoroutines := len(fds), runtime.NumGoroutine()

	close(release)

	for range runs {
		checkInterrupted()
	}

	// Eventually runs the check in one additional goroutine.
	require.Eventually(t, func() bool {
		fds, err := os.ReadDir("/proc/self/fd")

		return err == nil && len(fds) <= initialFDs &&
			runtime.NumGoroutine() <= initialGoroutines+1
	}, 2*time.Second, 10*time.Millisecond)
}
