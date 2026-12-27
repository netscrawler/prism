package connection_test

import (
	"testing"

	"prism/internal/connection"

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

func TestProviderRequiresKeyWhenDatabaseHasSecrets(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	expectConnectionStats(pool, 1, true)

	_, err := connection.NewProvider(t.Context(), q, nil)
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
		q,
		nil,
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
		q,
		nil,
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
			"id",
			"name",
			"kind",
			"properties",
			"secrets",
			"revision",
			"updated_at",
			"updated_by_id",
			"updated_by_login",
			"http_secret_name",
		}).AddRow(id, cachedConnectionName, string(connection.Grafana), []byte(`{"url":"`+url+`"}`), []byte(nil), revision, pgtype.Timestamptz{}, pgtype.UUID{}, "ctl", (*string)(nil)))
}
