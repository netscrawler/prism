package metrics

import (
	"errors"

	"support_bot/internal/cleanup"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	cleanupFinishedAt = prometheus.NewDesc(
		"sbot_cleanup_last_attempt_timestamp_seconds",
		"Unix-время завершения последней попытки очистки.",
		[]string{"cleanup"}, nil,
	)
	cleanupSuccess = prometheus.NewDesc(
		"sbot_cleanup_last_attempt_success",
		"Итог последней попытки очистки (1 при успехе и 0 при ошибке).",
		[]string{"cleanup"}, nil,
	)
)

// RegisterCleanup публикует результаты завершённых попыток очистки.
func RegisterCleanup(scheduler *cleanup.Scheduler) {
	if err := prometheus.Register(
		cleanupCollector{scheduler: scheduler},
	); err != nil {
		if _, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); !ok {
			panic(err)
		}
	}
}

type cleanupCollector struct {
	scheduler *cleanup.Scheduler
}

func (c cleanupCollector) Describe(out chan<- *prometheus.Desc) {
	out <- cleanupFinishedAt

	out <- cleanupSuccess
}

func (c cleanupCollector) Collect(out chan<- prometheus.Metric) {
	for kind, result := range c.scheduler.Snapshot() {
		var success float64

		if result.ErrorCode == "" {
			success = 1
		}

		out <- prometheus.MustNewConstMetric(cleanupFinishedAt, prometheus.GaugeValue,
			float64(result.FinishedAt.Unix()), string(kind))

		out <- prometheus.MustNewConstMetric(cleanupSuccess, prometheus.GaugeValue,
			success, string(kind))
	}
}
