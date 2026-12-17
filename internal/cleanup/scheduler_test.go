package cleanup

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSchedulerRetriesAndReportsEachCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var auditCalls, runCalls, artifactCalls, liveCalls int

		scheduler := New(
			slog.New(slog.DiscardHandler),
			Task{Kind: Audit, Every: Daily, Run: func(context.Context) error {
				auditCalls++
				if auditCalls == 1 {
					return errors.New("postgres://user:password@db.internal/db")
				}

				return nil
			}},
			Task{Kind: Runs, Every: Daily, Run: func(context.Context) error {
				runCalls++

				return nil
			}},
			Task{
				Kind:  Artifacts,
				Every: Hourly,
				Run: func(context.Context) error {
					artifactCalls++

					return nil
				},
			},
			Task{
				Kind:  LiveResults,
				Every: LiveInterval,
				Run: func(context.Context) error {
					liveCalls++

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
		require.Equal(t, 1, artifactCalls)
		require.Zero(t, liveCalls)

		raw, err := json.Marshal(first)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "db.internal")

		time.Sleep(LiveInterval)
		synctest.Wait()
		require.Equal(t, 1, liveCalls)
		require.Equal(t, 1, artifactCalls)

		time.Sleep(Hourly - LiveInterval)
		synctest.Wait()
		require.Equal(t, 2, artifactCalls)
		require.Equal(t, 1, auditCalls)

		time.Sleep(Daily - Hourly)
		synctest.Wait()

		latest := scheduler.Snapshot()
		require.True(t, latest[Runs].FinishedAt.After(first[Runs].FinishedAt))
		require.Empty(t, latest[Audit].ErrorCode)
		require.Equal(t, 2, auditCalls)
		require.Equal(t, 2, runCalls)
	})
}
