package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceMonitorCancelsExecution(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spill")
	require.NoError(t, os.WriteFile(path, []byte("over"), 0o600))

	ctx, finish := watchWorkspace(t.Context(), dir, 3)

	select {
	case <-ctx.Done():
		require.ErrorIs(t, context.Cause(ctx), ErrWorkspaceLimit)
	case <-time.After(4 * time.Second):
		t.Error("workspace monitor did not cancel execution")
	}

	require.NoError(t, os.Remove(path))
	require.ErrorIs(t, finish(), ErrWorkspaceLimit)
}
