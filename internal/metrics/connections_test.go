package metrics

import (
	"context"
	"log/slog"
	"math"
	"testing"

	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/require"
)

func TestConnectionsGauge(t *testing.T) {
	t.Parallel()

	t.Run("config", func(t *testing.T) {
		t.Parallel()

		registry, _ := setupConnectionsGauge(t, 0)
		assertConnectionsGauge(t, registry, connection.ConfigMode, 1)
	})

	t.Run("db", func(t *testing.T) {
		t.Parallel()

		registry, pool := setupConnectionsGauge(t, 2)
		expectConnectionCount(pool, 5)
		assertConnectionsGauge(t, registry, connection.DBMode, 5)

		expectConnectionCount(pool, 0)
		assertConnectionsGauge(t, registry, connection.DBMode, 0)

		pool.ExpectQuery("select count").
			WillReturnError(context.DeadlineExceeded)
		assertConnectionsGauge(t, registry, connection.DBMode, math.NaN())
	})
}

func setupConnectionsGauge(
	t *testing.T,
	initialCount int64,
) (*prometheus.Registry, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, pool.ExpectationsWereMet())
		pool.Close()
	})

	expectConnectionCount(pool, initialCount)

	entries := []connection.Entry{{
		Kind: connection.Grafana, Name: "alerts",
		Config: connection.GrafanaConfig{URL: "https://grafana.example"},
	}}
	source, err := connection.NewProvider(
		t.Context(),
		entries,
		sqlcgen.New(pool),
		nil,
		slog.New(slog.DiscardHandler),
	)
	require.NoError(t, err)

	registry := prometheus.NewPedanticRegistry()
	require.NoError(t, registry.Register(newConnectionsGauge(source)))

	return registry, pool
}

func expectConnectionCount(pool pgxmock.PgxPoolIface, count int64) {
	pool.ExpectQuery("select count").WillReturnRows(
		pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(count, false),
	)
}

func assertConnectionsGauge(
	t *testing.T,
	registry *prometheus.Registry,
	mode connection.Mode,
	value float64,
) {
	t.Helper()

	families, err := registry.Gather()
	require.NoError(t, err)
	require.Len(t, families, 1)
	require.Equal(t, "sbot_connections_total", families[0].GetName())
	require.Equal(t, "GAUGE", families[0].GetType().String())

	samples := families[0].GetMetric()
	require.Len(t, samples, 1)

	labels := samples[0].GetLabel()
	require.Len(t, labels, 1)
	require.Equal(t, "source", labels[0].GetName())
	require.Equal(t, string(mode), labels[0].GetValue())

	reading := samples[0].GetGauge().GetValue()
	if math.IsNaN(value) {
		require.True(t, math.IsNaN(reading))

		return
	}

	require.InDelta(t, value, reading, 0)
}
