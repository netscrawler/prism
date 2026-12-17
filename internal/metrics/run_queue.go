package metrics

import (
	"context"
	"errors"
	"math"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	runQueueDepth = prometheus.NewDesc(
		"sbot_run_queue_depth", "Запуски, ожидающие в очереди.", nil, nil,
	)
	runQueueRunning = prometheus.NewDesc(
		"sbot_run_queue_running", "Исполняемые запуски.", nil, nil,
	)
	runQueueRunningByKind = prometheus.NewDesc(
		"sbot_run_queue_running_by_kind", "Исполняемые запуски по типу.",
		[]string{lKind}, nil,
	)
	runQueueCompleted = prometheus.NewDesc(
		"sbot_run_queue_completed",
		"Завершённые запуски в журнале по состоянию и типу.",
		[]string{"state", lKind},
		nil,
	)
)

// RegisterRunQueue регистрирует метрики состояний запусков из журнала.
func RegisterRunQueue(q *sqlcgen.Queries) {
	if err := prometheus.Register(runQueueCollector{q: q}); err != nil {
		if _, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); !ok {
			panic(err)
		}
	}
}

type runQueueCollector struct {
	q *sqlcgen.Queries
}

func (c runQueueCollector) Describe(out chan<- *prometheus.Desc) {
	out <- runQueueDepth

	out <- runQueueRunning

	out <- runQueueRunningByKind

	out <- runQueueCompleted
}

func (c runQueueCollector) Collect(out chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	counts, err := c.q.CountRunsByStateAndKind(ctx)

	var queued, running float64

	if err != nil {
		queued, running = math.NaN(), math.NaN()
	}

	for _, row := range counts {
		count := float64(row.Total)

		switch row.State {
		case "queued":
			queued += count
		case "running":
			running += count
			out <- prometheus.MustNewConstMetric(
				runQueueRunningByKind, prometheus.GaugeValue, count, row.Kind,
			)

		default:
			out <- prometheus.MustNewConstMetric(
				runQueueCompleted, prometheus.GaugeValue, count, row.State, row.Kind,
			)
		}
	}

	out <- prometheus.MustNewConstMetric(runQueueDepth, prometheus.GaugeValue, queued)

	out <- prometheus.MustNewConstMetric(runQueueRunning, prometheus.GaugeValue, running)
}
