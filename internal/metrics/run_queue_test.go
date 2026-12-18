package metrics

import (
	"strings"
	"testing"

	"prism/internal/db/sqlcgen"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/require"
)

func TestRunQueueMetrics(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	pool.ExpectQuery("CountRunsByStateAndKind").WillReturnRows(
		pgxmock.NewRows([]string{"state", "kind", "total"}).
			AddRow("queued", "telegram", int64(2)).
			AddRow("queued", "cron", int64(1)).
			AddRow("running", "public", int64(1)).
			AddRow("running", "telegram", int64(2)).
			AddRow("cancelled", "test", int64(1)).
			AddRow("skipped", "cron", int64(1)),
	)

	registry := prometheus.NewPedanticRegistry()
	require.NoError(
		t,
		registry.Register(runQueueCollector{q: sqlcgen.New(pool)}),
	)

	require.NoError(t, testutil.GatherAndCompare(registry, strings.NewReader(`
		# HELP prism_run_queue_completed Завершённые запуски в журнале по состоянию и типу.
		# TYPE prism_run_queue_completed gauge
		prism_run_queue_completed{kind="cron",state="skipped"} 1
		prism_run_queue_completed{kind="test",state="cancelled"} 1
		# HELP prism_run_queue_depth Запуски, ожидающие в очереди.
		# TYPE prism_run_queue_depth gauge
		prism_run_queue_depth 3
		# HELP prism_run_queue_running Исполняемые запуски.
		# TYPE prism_run_queue_running gauge
		prism_run_queue_running 3
		# HELP prism_run_queue_running_by_kind Исполняемые запуски по типу.
		# TYPE prism_run_queue_running_by_kind gauge
		prism_run_queue_running_by_kind{kind="telegram"} 2
		prism_run_queue_running_by_kind{kind="public"} 1
	`)))
	require.NoError(t, pool.ExpectationsWereMet())
}
