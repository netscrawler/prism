package cleanup

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSchedulerRetriesAndReportsEachCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var auditCalls, runCalls, artifactCalls, liveCalls atomic.Int32

		scheduler := New(
			slog.New(slog.DiscardHandler),
			Task{Kind: Audit, Every: Daily, Run: func(context.Context) error {
				if auditCalls.Add(1) == 1 {
					return errors.New("postgres://user:password@db.internal/db")
				}

				return nil
			}},
			Task{Kind: Runs, Every: Daily, Run: func(context.Context) error {
				runCalls.Add(1)

				return nil
			}},
			Task{
				Kind:  Artifacts,
				Every: Hourly,
				Run: func(context.Context) error {
					artifactCalls.Add(1)

					return nil
				},
			},
			Task{
				Kind:  LiveResults,
				Every: LiveInterval,
				Run: func(context.Context) error {
					liveCalls.Add(1)

					return nil
				},
			},
		)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go scheduler.Run(ctx)

		synctest.Wait()

		first := scheduler.Snapshot()
		require.Equal(t, "cleanup_failed", first[Audit].ErrorCode)
		require.Empty(t, first[Runs].ErrorCode)
		require.Equal(t, int32(1), artifactCalls.Load())
		require.Zero(t, liveCalls.Load())

		raw, err := json.Marshal(first)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "db.internal")

		time.Sleep(LiveInterval)
		synctest.Wait()
		require.Equal(t, int32(1), liveCalls.Load())
		require.Equal(t, int32(1), artifactCalls.Load())

		time.Sleep(Hourly - LiveInterval)
		synctest.Wait()
		require.Equal(t, int32(2), artifactCalls.Load())
		require.Equal(t, int32(1), auditCalls.Load())

		time.Sleep(Daily - Hourly)
		synctest.Wait()

		latest := scheduler.Snapshot()
		require.True(t, latest[Runs].FinishedAt.After(first[Runs].FinishedAt))
		require.Empty(t, latest[Audit].ErrorCode)
		require.Equal(t, int32(2), auditCalls.Load())
		require.Equal(t, int32(2), runCalls.Load())
	})
}
