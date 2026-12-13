package metrics

import (
	"context"
	"errors"
	"math"
	"time"

	"support_bot/internal/connection"

	"github.com/prometheus/client_golang/prometheus"
)

// RegisterConnections регистрирует число подключений в активном источнике.
func RegisterConnections(source *connection.Source) {
	if err := prometheus.Register(newConnectionsGauge(source)); err != nil {
		if _, ok := errors.AsType[prometheus.AlreadyRegisteredError](err); !ok {
			panic(err)
		}
	}
}

func newConnectionsGauge(source *connection.Source) prometheus.GaugeFunc {
	//nolint:promlinter // Имя gauge задано в OpenSpec S1.1.
	return prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Namespace:   "sbot",
		Name:        "connections_total",
		Help:        "Число подключений в активном источнике настроек.",
		ConstLabels: prometheus.Labels{"source": string(source.Mode())},
	}, func() float64 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()

		status, err := source.Status(ctx)
		if err != nil {
			return math.NaN()
		}

		return float64(status.Count)
	})
}
