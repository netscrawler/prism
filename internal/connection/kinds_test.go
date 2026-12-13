package connection_test

import (
	"encoding/json"
	"testing"
	"time"

	"support_bot/internal/connection"

	"github.com/stretchr/testify/require"
)

func TestKindSchemaMarksSecretFields(t *testing.T) {
	t.Parallel()

	schema, ok := connection.Postgres.Schema()
	require.True(t, ok)
	require.True(t, schema.Properties["dsn"].Secret)
	require.Contains(t, schema.Properties, "read_only")
	require.Contains(t, schema.Properties, "statement_timeout")
	require.Contains(t, schema.Properties, "max_conns")
	require.False(t, schema.Properties["read_only"].Secret)

	schema, ok = connection.Prometheus.Schema()
	require.True(t, ok)
	require.True(t, schema.Properties["bearer_token"].Secret)

	basicAuth := schema.Properties["basic_auth"].Properties
	require.True(t, basicAuth["password"].Secret)
	require.False(t, basicAuth["user"].Secret)
}

func TestKindValidatePrometheus(t *testing.T) {
	t.Parallel()

	cfg := connection.PrometheusConfig{
		URL:           "https://prometheus.example",
		Grafana:       "ops",
		DatasourceUID: "prom",
	}
	require.ErrorContains(
		t,
		connection.Prometheus.Validate(cfg, nil),
		"set either url or grafana",
	)

	cfg.URL = ""
	require.ErrorContains(t, connection.Prometheus.Validate(cfg, nil), "ops")

	validateErr := connection.Prometheus.Validate(cfg, func(name string) bool {
		return name == "ops"
	})
	require.NoError(t, validateErr)
}

func TestPostgresConfigReadsOriginalJSONNames(t *testing.T) {
	t.Parallel()

	var cfg connection.PostgresConfig

	err := json.Unmarshal(
		[]byte(`{"ReadOnly":false,"StatementTimeout":1000000000,"MaxConns":7}`),
		&cfg,
	)
	require.NoError(t, err)
	require.NotNil(t, cfg.ReadOnly)
	require.False(t, *cfg.ReadOnly)
	require.Equal(t, time.Second, cfg.StatementTimeout)
	require.EqualValues(t, 7, cfg.MaxConns)
}
