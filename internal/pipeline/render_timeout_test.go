package pipeline

import (
	"context"
	"testing"
	"time"

	"prism/internal/export/layout"
	"prism/internal/models"

	"github.com/stretchr/testify/require"
)

func TestRenderTimeoutKeepsFormat(t *testing.T) {
	t.Parallel()

	node := graphNode{
		result:    &NodeResult{Status: Failed},
		telemetry: &models.RunNodeTelemetry{},
	}
	node.finishTelemetry(
		t.Context(),
		time.Now(),
		renderError("funnel", layout.FormatPDF, "", context.DeadlineExceeded),
	)
	require.Equal(t, "failed", node.telemetry.State)
	require.Equal(t, "timeout", node.telemetry.Code)
	require.Equal(t, "pdf", node.telemetry.FailedFormat)
}
