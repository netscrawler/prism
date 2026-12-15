package runqueue

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExecutorStopCancelsActiveRunsAfterGrace(t *testing.T) {
	t.Parallel()

	const grace = 10 * time.Millisecond

	claims, cancelClaims := context.WithCancel(t.Context())
	runs, cancelRuns := context.WithCancel(t.Context())

	defer cancelClaims()
	defer cancelRuns()

	done := make(chan struct{})
	executor := &Executor{
		grace:        grace,
		cancelClaims: cancelClaims,
		cancelRuns:   cancelRuns,
		done:         done,
	}

	go func() {
		<-runs.Done()
		close(done)
	}()

	started := time.Now()

	require.NoError(t, executor.Stop(t.Context()))
	require.GreaterOrEqual(t, time.Since(started), grace)
	require.ErrorIs(t, claims.Err(), context.Canceled)
	require.ErrorIs(t, runs.Err(), context.Canceled)
}
