package metrics

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/prometheus/client_golang/prometheus"
)

var (
	artifactCleanupDeleted = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "sbot_artifact_cleanup_deleted_total",
		Help: "Удалённые при очистке записи артефактов.",
	})
	artifactCleanupErrors = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "sbot_artifact_cleanup_errors_total",
		Help: "Проходы очистки артефактов с ошибками.",
	})
)

// RegisterArtifactStorage регистрирует объём хранилища и счётчики его очистки.
func RegisterArtifactStorage(q *sqlcgen.Queries) {
	for _, collector := range []prometheus.Collector{
		newArtifactUsageGauge(q), artifactCleanupDeleted, artifactCleanupErrors,
	} {
		if err := prometheus.Register(collector); err != nil {
			if _, ok := errors.AsType[prometheus.AlreadyRegisteredError](
				err,
			); !ok {
				panic(err)
			}
		}
	}
}

func newArtifactUsageGauge(q *sqlcgen.Queries) prometheus.GaugeFunc {
	return prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: "sbot_artifact_storage_used_bytes",
		Help: "Байты артефактов, учтённые в квоте PostgreSQL.",
	}, func() float64 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		used, err := q.ArtifactStorageUsedBytes(ctx)
		if err != nil {
			return math.NaN()
		}

		return float64(used)
	})
}

// ObserveArtifactCleanup учитывает подтверждённые удаления и ошибки прохода.
func ObserveArtifactCleanup(deleted int64, err error) {
	artifactCleanupDeleted.Add(float64(deleted))

	if artifactCleanupFailed(err) {
		artifactCleanupErrors.Inc()
	}
}

func artifactCleanupFailed(err error) bool {
	if joined, ok := errors.AsType[interface {
		error
		Unwrap() []error
	}](err); ok {
		return slices.ContainsFunc(joined.Unwrap(), artifactCleanupFailed)
	}

	return err != nil && !errors.Is(err, context.Canceled)
}
