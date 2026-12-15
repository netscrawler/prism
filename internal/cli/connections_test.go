package cli

import (
	"encoding/base64"
	"errors"
	"net/netip"
	"path/filepath"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/config"
	"support_bot/internal/connection"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

const (
	importActor     = "system:operator"
	importPassword  = "test-grafana-import-password"
	importLockQuery = "select pg_advisory_xact_lock"
)

type importArg func(any) bool

var importAuditActor = audit.Actor{
	Login:  importActor,
	Method: audit.MethodCtl,
	OpID:   "test-import",
}

func (arg importArg) Match(value any) bool { return arg(value) }

type mockConnectionRow struct {
	id         pgtype.UUID
	properties []byte
	secrets    []byte
}

func TestImportConnectionsRepeatIsNoop(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Databases: map[string]connection.PostgresConfig{
			"analytics": {DSN: "postgres://reader:password@pg.example/db"},
		},
		Grafana: map[string]connection.GrafanaConfig{
			"ops": {URL: "https://grafana.example", Token: importPassword},
		},
		Prometheus: map[string]connection.PrometheusConfig{
			"metrics": {Grafana: "ops", DatasourceUID: "prom"},
		},
		Zabbix: map[string]connection.ZabbixConfig{
			"monitor": {URL: "https://zabbix.example", Token: "zabbix-token"},
		},
		HTTPSources: map[string]connection.HTTPConfig{
			"events": {BaseURL: "https://events.example"},
		},
		MetabaseDomain: "https://metabase.example",
		Jira: connection.JiraConfig{
			JiraHost:  "https://jira.example",
			AuthToken: "jira-token",
		},
		AppMetrica: connection.AppMetricaConfig{
			OAuthToken: "appmetrica-token",
		},
	}

	entries := cfg.ConnectionEntries()
	require.Len(t, entries, 8)

	for _, entry := range entries[5:] {
		require.Equal(t, connection.DefaultName, entry.Name)
	}

	pool, cipher := setupImport(t)
	rows := make([]*mockConnectionRow, len(entries))

	expectImportStart(pool)

	for i, entry := range entries {
		expectMissingImportRow(pool, entry)

		if entry.Kind == connection.Prometheus {
			pool.ExpectQuery("LockGrafanaForPrometheus").
				WithArgs("ops").
				WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgtype.UUID{Valid: true}))
		}

		rows[i] = expectImportInsert(pool, entry)
	}

	pool.ExpectCommit()

	n, err := importConnections(
		t.Context(),
		pool,
		cipher,
		entries,
		importAuditActor,
	)
	require.NoError(t, err)
	require.Equal(t, len(entries), n)

	expectImportStart(pool)

	for i, entry := range entries {
		expectExistingImportRow(pool, entry, rows[i])
	}

	pool.ExpectCommit()

	n, err = importConnections(
		t.Context(),
		pool,
		cipher,
		entries,
		importAuditActor,
	)
	require.NoError(t, err)
	require.Zero(t, n)
}

func TestImportConflictRollsBackEarlierWriteAndAudit(t *testing.T) {
	t.Parallel()

	pool, cipher := setupImport(t)
	entry := connection.Entry{
		Kind: connection.Grafana,
		Name: "ops",
		Config: connection.GrafanaConfig{
			URL:   "https://grafana.example",
			Token: importPassword,
		},
	}

	expectImportStart(pool)
	expectMissingImportRow(pool, entry)

	existing := expectImportInsert(pool, entry)
	pool.ExpectCommit()

	_, err := importConnections(
		t.Context(),
		pool,
		cipher,
		[]connection.Entry{entry},
		importAuditActor,
	)
	require.NoError(t, err)

	first := connection.Entry{
		Kind: connection.Metabase,
		Name: connection.DefaultName,
		Config: connection.MetabaseConfig{
			Domain: "https://private-metabase.example",
		},
	}

	const changedPassword = "changed-grafana-import-password"

	entry.Config = connection.GrafanaConfig{
		URL:   "https://grafana.example",
		Token: changedPassword,
	}

	expectImportStart(pool)
	expectMissingImportRow(pool, first)
	expectImportInsert(pool, first)
	expectExistingImportRow(pool, entry, existing)
	pool.ExpectRollback()

	n, err := importConnections(
		t.Context(),
		pool,
		cipher,
		[]connection.Entry{first, entry},
		importAuditActor,
	)
	require.Zero(t, n)
	require.ErrorContains(
		t,
		err,
		`grafana connection "ops" already exists with different settings`,
	)
	require.NotContains(t, err.Error(), importPassword)
	require.NotContains(t, err.Error(), changedPassword)
}

func TestImportHidesDatabaseErrorPayload(t *testing.T) {
	t.Parallel()

	pool, cipher := setupImport(t)
	pool.ExpectBegin()
	pool.ExpectExec(importLockQuery).WillReturnError(errors.New(importPassword))
	pool.ExpectRollback()

	n, err := importConnections(
		t.Context(),
		pool,
		cipher,
		nil,
		importAuditActor,
	)
	require.Zero(t, n)
	require.ErrorContains(t, err, "lock connection import")
	require.NotContains(t, err.Error(), importPassword)
}

func TestConnectionsCtlRejectsMissingExplicitConfig(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "missing.yaml")
	err := connectionsCtl([]string{"import", "-config", path})
	require.ErrorContains(t, err, "cannot access the specified -config file")
}

func setupImport(t *testing.T) (pgxmock.PgxPoolIface, *secret.Cipher) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, pool.ExpectationsWereMet())
		pool.Close()
	})

	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	return pool, cipher
}

func expectImportStart(pool pgxmock.PgxPoolIface) {
	pool.ExpectBegin()
	pool.ExpectExec(importLockQuery).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
}

func expectMissingImportRow(pool pgxmock.PgxPoolIface, entry connection.Entry) {
	pool.ExpectQuery("select id, name, kind, properties, secrets, revision").
		WithArgs(string(entry.Kind), entry.Name).
		WillReturnError(pgx.ErrNoRows)
}

func expectExistingImportRow(
	pool pgxmock.PgxPoolIface,
	entry connection.Entry,
	row *mockConnectionRow,
) {
	pool.ExpectQuery("select id, name, kind, properties, secrets, revision").
		WithArgs(string(entry.Kind), entry.Name).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "name", "kind", "properties", "secrets", "revision",
			"updated_at", "updated_by_id", "updated_by_login",
		}).AddRow(row.id, entry.Name, string(entry.Kind), row.properties, row.secrets,
			int64(1), pgtype.Timestamptz{}, pgtype.UUID{}, importActor))
}

func expectImportInsert(
	pool pgxmock.PgxPoolIface,
	entry connection.Entry,
) *mockConnectionRow {
	row := &mockConnectionRow{}
	pool.ExpectExec("insert into connections").WithArgs(
		importArg(func(value any) bool {
			row.id, _ = value.(pgtype.UUID)

			return row.id.Valid
		}),
		entry.Name, string(entry.Kind),
		importArg(func(value any) bool {
			row.properties, _ = value.([]byte)

			return len(row.properties) > 0
		}),
		importArg(func(value any) bool {
			var ok bool

			row.secrets, ok = value.([]byte)

			return ok
		}),
		pgtype.UUID{}, importActor,
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))

	pool.ExpectExec("insert into audit_events").WithArgs(
		pgtype.UUID{}, importActor, (*netip.Addr)(nil), "ctl", "connection.import",
		"connection", string(entry.Kind)+":"+entry.Name, "success", []byte("{}"),
		pgxmock.AnyArg(),
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	return row
}
