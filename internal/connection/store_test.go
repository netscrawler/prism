package connection_test

import (
	"encoding/base64"
	"testing"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

type bytesArgument func([]byte)

func TestStoreRejectsCredentialsInPublicProperties(t *testing.T) {
	t.Parallel()

	const (
		exposed       = "fixture-password"
		credentialURL = "https://user:" + exposed + "@example.test"
	)

	tests := []struct {
		name string
		kind connection.Kind
		cfg  any
	}{
		{
			"http URL",
			connection.HTTP,
			connection.HTTPConfig{BaseURL: credentialURL},
		},
		{
			"prometheus URL",
			connection.Prometheus,
			connection.PrometheusConfig{URL: credentialURL},
		},
		{
			"grafana URL",
			connection.Grafana,
			connection.GrafanaConfig{URL: credentialURL},
		},
		{
			"zabbix URL",
			connection.Zabbix,
			connection.ZabbixConfig{URL: credentialURL, Token: "test"},
		},
		{
			"jira URL",
			connection.Jira,
			connection.JiraConfig{JiraHost: credentialURL, AuthToken: "test"},
		},
		{
			"metabase URL",
			connection.Metabase,
			connection.MetabaseConfig{Domain: credentialURL},
		},
		{"authorization header", connection.HTTP, connection.HTTPConfig{
			BaseURL: "https://example.test",
			Headers: map[string]string{"aUtHoRiZaTiOn": exposed},
		}},
		{"custom auth header", connection.HTTP, connection.HTTPConfig{
			BaseURL:    "https://example.test",
			Auth:       "header",
			AuthHeader: httplib.XSourceSecret,
			Headers:    map[string]string{"x-source-secret": exposed},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			q, pool, cipher := setupConnectionStore(t)
			s := connection.NewStore(q, cipher)
			_, err := s.Insert(
				t.Context(),
				tt.kind,
				"fixture",
				tt.cfg,
				connection.Actor{},
			)
			require.ErrorIs(t, err, connection.ErrUnsafeProperties)
			require.NotContains(t, err.Error(), exposed)
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func (capture bytesArgument) Match(value any) bool {
	raw, ok := value.([]byte)
	if ok {
		capture(raw)
	}

	return ok
}

func TestStoreEncryptsAndRestoresNestedSecret(t *testing.T) {
	t.Parallel()

	const (
		name     = "monitoring"
		password = "test-prometheus-password"
	)

	q, pool, cipher := setupConnectionStore(t)
	store := connection.NewStore(q, cipher)
	cfg := connection.PrometheusConfig{
		URL: "https://prom.example",
		BasicAuth: &connection.PrometheusBasicAuth{
			User:     "reader",
			Password: password,
		},
	}

	var properties, ciphertext []byte

	pool.ExpectExec("insert into connections").
		WithArgs(
			pgxmock.AnyArg(), name, string(connection.Prometheus),
			bytesArgument(func(raw []byte) { properties = raw }),
			bytesArgument(func(raw []byte) { ciphertext = raw }),
			pgtype.UUID{}, "ctl", (*string)(nil),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	id, err := store.Insert(
		t.Context(),
		connection.Prometheus,
		name,
		cfg,
		connection.Actor{Login: "ctl"},
	)
	require.NoError(t, err)
	require.True(t, id.Valid)
	require.NotContains(t, string(properties), "password")
	require.Contains(t, string(properties), "reader")
	require.NotEmpty(t, ciphertext)
	require.NotContains(t, string(ciphertext), password)

	expectConnectionRow(
		pool,
		id,
		connection.Prometheus,
		name,
		properties,
		ciphertext,
	)

	entry, err := store.Get(t.Context(), connection.Prometheus, name)
	require.NoError(t, err)
	require.Equal(t, id, entry.ID)
	require.Equal(t, int64(4), entry.Revision)
	require.Equal(t, cfg, entry.Config)
	require.Equal(t, "***", secret.Redact(password))

	otherName := "staging"
	expectConnectionRow(
		pool,
		id,
		connection.Prometheus,
		otherName,
		properties,
		ciphertext,
	)

	_, err = store.Get(t.Context(), connection.Prometheus, otherName)
	require.ErrorContains(t, err, "cipher")
	require.NotContains(t, err.Error(), password)

	expectConnectionRow(
		pool,
		id,
		connection.Grafana,
		name,
		properties,
		ciphertext,
	)

	_, err = store.Get(t.Context(), connection.Grafana, name)
	require.ErrorContains(t, err, "cipher")
	require.NotContains(t, err.Error(), password)
}

func TestStoreRegistersPostgresDSNAndPassword(t *testing.T) {
	t.Parallel()

	const (
		name     = "billing"
		password = "test-postgres-password"
		dsn      = "postgres://reader:" + password + "@localhost/db"
	)

	q, pool, cipher := setupConnectionStore(t)
	store := connection.NewStore(q, cipher)

	var properties, ciphertext []byte

	pool.ExpectExec("insert into connections").
		WithArgs(
			pgxmock.AnyArg(), name, string(connection.Postgres),
			bytesArgument(func(raw []byte) { properties = raw }),
			bytesArgument(func(raw []byte) { ciphertext = raw }),
			pgtype.UUID{}, "ctl", (*string)(nil),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	cfg := connection.PostgresConfig{DSN: dsn}
	id, err := store.Insert(
		t.Context(),
		connection.Postgres,
		name,
		cfg,
		connection.Actor{Login: "ctl"},
	)
	require.NoError(t, err)
	require.NotContains(t, string(properties), "dsn")
	require.NotContains(t, string(ciphertext), dsn)

	expectConnectionRow(
		pool,
		id,
		connection.Postgres,
		name,
		properties,
		ciphertext,
	)

	entry, err := store.Get(t.Context(), connection.Postgres, name)
	require.NoError(t, err)
	require.Equal(t, cfg, entry.Config)
	require.Equal(
		t,
		"*** ***",
		secret.Redact(dsn+" "+password),
	)
}

func TestStoreRequiresKeyOnlyForSecretValues(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	store := connection.NewStore(q, nil)

	_, err := store.Insert(t.Context(), connection.Grafana, "ops",
		connection.GrafanaConfig{Token: "test-token"}, connection.Actor{})
	require.ErrorContains(t, err, "PRISM_SECRETS_KEY")

	pool.ExpectExec("insert into connections").
		WithArgs(
			pgxmock.AnyArg(),
			"local", string(connection.Metabase), pgxmock.AnyArg(),
			[]byte(nil), pgtype.UUID{}, "", (*string)(nil),
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	_, err = store.Insert(
		t.Context(),
		connection.Metabase,
		"local",
		connection.MetabaseConfig{
			Domain: "https://mb.example",
		},
		connection.Actor{},
	)
	require.NoError(t, err)
}

func setupConnectionStore(
	t *testing.T,
) (*sqlcgen.Queries, pgxmock.PgxPoolIface, *secret.Cipher) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, pool.ExpectationsWereMet())
		pool.Close()
	})

	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	cipher, err := secret.NewCipher(key)
	require.NoError(t, err)

	return sqlcgen.New(pool), pool, cipher
}

func expectConnectionRow(
	pool pgxmock.PgxPoolIface,
	id pgtype.UUID,
	kind connection.Kind,
	name string,
	properties, ciphertext []byte,
) {
	pool.ExpectQuery("select id, name, kind, properties, secrets, revision").
		WithArgs(string(kind), name).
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
		}).AddRow(id, name, string(kind), properties, ciphertext, int64(4), pgtype.Timestamptz{}, pgtype.UUID{}, "ctl", (*string)(nil)))
}

func TestStoreGetWithoutKey(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	store := connection.NewStore(q, nil)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	expectConnectionRow(
		pool,
		id,
		connection.Grafana,
		"ops",
		[]byte(`{}`),
		[]byte("ciphertext"),
	)

	_, err := store.Get(t.Context(), connection.Grafana, "ops")
	require.ErrorContains(t, err, "PRISM_SECRETS_KEY")
}

func TestStoreRejectsCredentialsFromStoredPublicProperties(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	store := connection.NewStore(q, nil)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	expectConnectionRow(
		pool,
		id,
		connection.HTTP,
		"fixture",
		[]byte(
			`{"base_url":"https://example.test","headers":{"Cookie":"fixture-secret"}}`,
		),
		nil,
	)

	_, err := store.Get(t.Context(), connection.HTTP, "fixture")
	require.ErrorIs(t, err, connection.ErrUnsafeProperties)
	require.NotContains(t, err.Error(), "fixture-secret")
}

func TestStoreIgnoresSecretsFromProperties(t *testing.T) {
	t.Parallel()

	q, pool, _ := setupConnectionStore(t)
	store := connection.NewStore(q, nil)
	id := pgtype.UUID{Bytes: uuid.New(), Valid: true}

	properties := []byte(
		`{"bearer_token":"unsafe","basic_auth":{"user":"reader","password":"unsafe"}}`,
	)
	expectConnectionRow(pool, id, connection.Prometheus, "ops", properties, nil)

	entry, err := store.Get(t.Context(), connection.Prometheus, "ops")
	require.NoError(t, err)
	require.Equal(t, connection.PrometheusConfig{
		BasicAuth: &connection.PrometheusBasicAuth{User: "reader"},
	}, entry.Config)
}
