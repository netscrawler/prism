package connection_test

import (
	"bytes"
	"log/slog"
	"testing"

	"support_bot/internal/connection"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

const (
	connectionStatsQuery = "select count"
	cachedConnectionName = "ops"
)

func TestProviderUsesConfigWithEmptyDatabase(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	expectConnectionStats(pool, 0, false)

	entries := []connection.Entry{
		{
			Kind: connection.Prometheus,
			Name: "metrics",
			Config: connection.PrometheusConfig{
				Grafana:       "ops",
				DatasourceUID: "prom",
			},
		},
		{
			Kind:   connection.Grafana,
			Name:   "ops",
			Config: connection.GrafanaConfig{URL: "https://grafana.example"},
		},
	}

	source, err := connection.NewProvider(
		t.Context(),
		entries,
		q,
		nil,
		slog.Default(),
	)
	require.NoError(t, err)
	require.Equal(t, connection.ConfigMode, source.Mode())

	entry, err := source.Get(t.Context(), connection.Grafana, "ops")
	require.NoError(t, err)
	require.Equal(t, entries[1], entry)

	_, err = source.Get(t.Context(), connection.Prometheus, "ops")
	require.ErrorIs(t, err, connection.ErrNotFound)

	hasGrafana, err := source.HasKind(t.Context(), connection.Grafana)
	require.NoError(t, err)
	require.True(t, hasGrafana)

	hasZabbix, err := source.HasKind(t.Context(), connection.Zabbix)
	require.NoError(t, err)
	require.False(t, hasZabbix)
}

func TestProviderValidatesOnlyActiveConfig(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	expectConnectionStats(pool, 2, false)

	var logs bytes.Buffer

	log := slog.New(slog.NewTextHandler(&logs, nil))
	entries := []connection.Entry{
		{
			Kind: connection.Jira,
			Name: connection.DefaultName,
			Config: connection.JiraConfig{
				JiraHost: "https://internal-jira.invalid",
			},
		},
		{
			Kind: connection.Prometheus,
			Name: "old-metrics",
			Config: connection.PrometheusConfig{
				Grafana:       "removed",
				DatasourceUID: "prom",
			},
		},
	}

	source, err := connection.NewProvider(t.Context(), entries, q, nil, log)
	require.NoError(t, err)
	require.Equal(t, connection.DBMode, source.Mode())
	require.Contains(t, logs.String(), "level=WARN")
	require.NotContains(t, logs.String(), "internal-jira")
	require.NotContains(t, logs.String(), "old-metrics")

	pool.ExpectQuery("select exists").
		WithArgs(string(connection.Grafana)).
		WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))

	present, err := source.HasKind(t.Context(), connection.Grafana)
	require.NoError(t, err)
	require.True(t, present)

	expectConnectionStampError(
		pool,
		connection.Prometheus,
		"old-metrics",
		pgx.ErrNoRows,
	)

	_, err = source.Get(t.Context(), connection.Prometheus, "old-metrics")
	require.ErrorIs(t, err, connection.ErrNotFound)

	expectConnectionStats(pool, 0, false)

	_, err = connection.NewProvider(t.Context(), entries, q, nil, log)
	require.ErrorContains(t, err, "jira.auth_token")

	expectConnectionStats(pool, 0, false)

	_, err = connection.NewProvider(t.Context(), entries[1:], q, nil, log)
	require.ErrorContains(t, err, "removed")
}

func TestProviderRequiresKeyWhenDatabaseHasSecrets(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	expectConnectionStats(pool, 1, true)

	_, err := connection.NewProvider(t.Context(), nil, q, nil, slog.Default())
	require.ErrorIs(t, err, connection.ErrNoSecretsKey)
}

func TestProviderCachesAndRefreshesDatabaseEntries(t *testing.T) {
	t.Parallel()

	const (
		idleURL      = "https://grafana.example"
		updatedURL   = "https://new-grafana.example"
		recreatedURL = "https://recreated-grafana.example"
	)

	q, pool, _ := setupConnectionStore(t)
	expectConnectionStats(pool, 1, false)

	source, err := connection.NewProvider(
		t.Context(),
		nil,
		q,
		nil,
		slog.Default(),
	)
	require.NoError(t, err)

	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	expectGrafanaStamp(pool, id, 5)
	expectGrafanaVersion(pool, id, idleURL, 5)
	expectGrafanaStamp(pool, id, 5)

	for range 2 {
		entry, getErr := source.Get(
			t.Context(),
			connection.Grafana,
			cachedConnectionName,
		)
		require.NoError(t, getErr)
		require.Equal(t, id, entry.ID)
		require.Equal(t, int64(5), entry.Revision)
		require.Equal(t, connection.GrafanaConfig{URL: idleURL}, entry.Config)
	}

	expectGrafanaStamp(pool, id, 6)
	expectGrafanaVersion(pool, id, updatedURL, 6)

	entry, err := source.Get(
		t.Context(),
		connection.Grafana,
		cachedConnectionName,
	)
	require.NoError(t, err)
	require.Equal(t, int64(6), entry.Revision)
	require.Equal(t, connection.GrafanaConfig{URL: updatedURL}, entry.Config)

	otherID := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	expectGrafanaStamp(pool, otherID, 6)
	expectGrafanaVersion(pool, otherID, recreatedURL, 6)

	entry, err = source.Get(
		t.Context(),
		connection.Grafana,
		cachedConnectionName,
	)
	require.NoError(t, err)
	require.Equal(t, otherID, entry.ID)
	require.Equal(t, connection.GrafanaConfig{URL: recreatedURL}, entry.Config)

	expectConnectionStampError(
		pool,
		connection.Grafana,
		cachedConnectionName,
		pgx.ErrNoRows,
	)

	_, err = source.Get(t.Context(), connection.Grafana, cachedConnectionName)
	require.ErrorIs(t, err, connection.ErrNotFound)
}

func TestProviderConcurrentCacheMiss(t *testing.T) {
	t.Parallel()

	const (
		readers = 8
		url     = "https://grafana.example"
	)

	q, pool, _ := setupConnectionStore(t)
	expectConnectionStats(pool, 1, false)

	source, err := connection.NewProvider(
		t.Context(),
		nil,
		q,
		nil,
		slog.Default(),
	)
	require.NoError(t, err)

	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	pool.MatchExpectationsInOrder(false)

	for range readers {
		expectGrafanaStamp(pool, id, 5)
		expectGrafanaVersion(pool, id, url, 5).Maybe()
	}

	type result struct {
		entry connection.Entry
		err   error
	}

	results := make(chan result, readers)
	for range readers {
		go func() {
			entry, getErr := source.Get(
				t.Context(),
				connection.Grafana,
				cachedConnectionName,
			)
			results <- result{entry, getErr}
		}()
	}

	for range readers {
		got := <-results
		require.NoError(t, got.err)
		require.Equal(t, id, got.entry.ID)
		require.Equal(t, connection.GrafanaConfig{URL: url}, got.entry.Config)
	}
}

func expectConnectionStats(
	pool pgxmock.PgxPoolIface,
	count int64,
	secrets bool,
) {
	pool.ExpectQuery(connectionStatsQuery).
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(count, secrets))
}

func expectGrafanaStamp(
	pool pgxmock.PgxPoolIface,
	id pgtype.UUID,
	revision int64,
) {
	pool.ExpectQuery("select id, revision from connections").
		WithArgs(string(connection.Grafana), cachedConnectionName).
		WillReturnRows(pgxmock.NewRows([]string{"id", "revision"}).AddRow(id, revision))
}

func expectConnectionStampError(
	pool pgxmock.PgxPoolIface,
	kind connection.Kind,
	name string,
	err error,
) {
	pool.ExpectQuery("select id, revision from connections").
		WithArgs(string(kind), name).
		WillReturnError(err)
}

func expectGrafanaVersion(
	pool pgxmock.PgxPoolIface,
	id pgtype.UUID,
	url string,
	revision int64,
) *pgxmock.ExpectedQuery {
	return pool.ExpectQuery("select id, name, kind, properties, secrets, revision").
		WithArgs(string(connection.Grafana), cachedConnectionName).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "name", "kind", "properties", "secrets", "revision",
			"updated_at", "updated_by_id", "updated_by_login",
		}).AddRow(id, cachedConnectionName, string(connection.Grafana), []byte(`{"url":"`+url+`"}`), []byte(nil), revision, pgtype.Timestamptz{}, pgtype.UUID{}, "ctl"))
}
