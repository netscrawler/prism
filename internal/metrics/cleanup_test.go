package metrics

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"

	"support_bot/internal/cleanup"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestCleanupCollector(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		scheduler := cleanup.New(
			slog.New(slog.DiscardHandler),
			cleanup.Task{
				Kind:  cleanup.Audit,
				Every: cleanup.Daily,
				Run: func(context.Context) error {
					return errors.New("database unavailable")
				},
			},
			cleanup.Task{
				Kind:  cleanup.Runs,
				Every: cleanup.Daily,
				Run: func(context.Context) error {
					return nil
				},
			},
		)

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		go scheduler.Run(ctx)

		synctest.Wait()

		collector := cleanupCollector{scheduler: scheduler}

		require.Equal(
			t,
			2,
			testutil.CollectAndCount(
				collector,
				"sbot_cleanup_last_attempt_timestamp_seconds",
			),
		)
		require.NoError(
			t,
			testutil.CollectAndCompare(
				collector,
				strings.NewReader(`
# HELP sbot_cleanup_last_attempt_success Итог последней попытки очистки (1 при успехе и 0 при ошибке).
# TYPE sbot_cleanup_last_attempt_success gauge
sbot_cleanup_last_attempt_success{cleanup="audit"} 0
sbot_cleanup_last_attempt_success{cleanup="runs"} 1
`),
				"sbot_cleanup_last_attempt_success",
			),
		)
	})
}
