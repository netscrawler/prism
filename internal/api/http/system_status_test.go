package http

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	openapi "support_bot/docs/lk"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/cleanup"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/lk"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/status"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestSystemStatusDegrades(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	pool.MatchExpectationsInOrder(false)
	lookupSessionRole(pool, auth.RoleAdmin, false)

	const dsn = "postgres://secret_user:secret_pass@db.internal/example"

	pool.ExpectPing().WillReturnError(errors.New(dsn))
	pool.ExpectQuery("select version from schema_info").
		WillReturnError(errors.New(dsn))
	pool.ExpectQuery("CountQueuedRuns").
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(3))).
		WillDelayFor(3 * time.Second)
	pool.ExpectQuery("GetSchedulerState").WillReturnRows(pgxmock.NewRows(
		[]string{
			"singleton",
			"desired_revision",
			"applied_revision",
			"state",
			"error_code",
			"updated_at",
		},
	).AddRow(true, int64(4), int64(3), "error", new(dsn), pgtype.Timestamptz{
		Time: time.Now().Add(-30 * time.Second), Valid: true,
	}))
	pool.ExpectQuery("ArtifactStorageUsedBytes").
		WillReturnRows(pgxmock.NewRows([]string{"used_bytes"}).AddRow(int64(123)))
	pool.ExpectQuery("GetConnectionStats").
		WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(int64(0), false))

	cleanups := cleanup.New(
		slog.New(slog.DiscardHandler),
		cleanup.Task{
			Kind:  cleanup.Artifacts,
			Every: cleanup.Hourly,
			Run:   func(context.Context) error { return nil },
		},
		cleanup.Task{
			Kind:  cleanup.Runs,
			Every: cleanup.Daily,
			Run:   func(context.Context) error { return errors.New(dsn) },
		},
	)
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})

	go func() {
		defer close(done)

		cleanups.Run(ctx)
	}()

	t.Cleanup(func() {
		stop()
		<-done
	})
	require.Eventually(t, func() bool {
		return cleanups.Snapshot()[cleanup.Runs].ErrorCode == "cleanup_failed"
	}, time.Second, time.Millisecond)

	rec := systemStatusResponse(
		pool,
		status.New(pool, "v1.2.3", nil, func() bool { return true }, cleanups),
	)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	validateSystemStatusContract(t, rec.Body.Bytes())
	require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	require.NotContains(t, rec.Body.String(), dsn)
	require.Contains(
		t,
		rec.Body.String(),
		`"database":{"available":false,"error_code":"unavailable"}`,
	)
	require.Contains(
		t,
		rec.Body.String(),
		`"schema":{"version":null,"error_code":"unavailable"}`,
	)
	require.Contains(
		t,
		rec.Body.String(),
		`"queue":{"length":null,"error_code":"timeout"}`,
	)
	require.Contains(t, rec.Body.String(), `"last_error_code":"unknown"`)
	require.Contains(
		t,
		rec.Body.String(),
		`"artifacts":{"used_bytes":123,"last_cleanup":"`,
	)
	require.Contains(t, rec.Body.String(), `"error_code":"cleanup_failed"`)
	require.Contains(
		t,
		rec.Body.String(),
		`"connections":{"source":"db","count":0}`,
	)
	require.Contains(
		t,
		rec.Body.String(),
		`"ldap":{"configured":false,"last_success":null,"last_error_code":null}`,
	)

	var got struct {
		Scheduler struct {
			LagSeconds float64 `json:"lag_seconds"`
		} `json:"scheduler"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.InDelta(t, 30, got.Scheduler.LagSeconds, 2)
	require.NoError(t, pool.ExpectationsWereMet())
}

func TestPostgresSystemStatusA24(t *testing.T) {
	t.Parallel()

	const (
		ldapHost = "directory-a24.internal:636"
		ldapDN   = "cn=sbot-a24,dc=internal"
		ldapPass = "ldap-password-a24"
		connName = "connection-name-a24"
		connHost = "database-a24.internal"
		connPass = "connection-password-a24"
		dsn      = "postgres://sbot:" + connPass + "@" + connHost + "/private"
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	account := uuid.New()

	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, source, role)
		values ($1, 'admin', 'local', 'admin')
	`, account)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into sessions (id, account_id, token_hash, csrf_token, created_at, last_request_at)
		values ($1, $2, $3, 'csrf', now(), now())
	`, uuid.New(), account, auth.HashToken(gateTok))
	require.NoError(t, err)

	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	connections := connection.NewStore(sqlcgen.New(pool), cipher)

	_, err = connections.Insert(ctx, connection.Postgres, connName,
		connection.PostgresConfig{DSN: dsn}, connection.Actor{Login: "admin"})
	require.NoError(t, err)

	directory, err := ldap.New(lk.LDAPConfig{
		Servers: []string{ldapHost}, Mode: "ldaps", BaseDN: "dc=internal",
		BindDN: ldapDN, BindPassword: ldapPass,
	})
	require.NoError(t, err)

	rec := systemStatusResponse(pool, status.New(
		pool,
		"v1.2.3",
		auth.NewLDAPSync(pool, directory),
		func() bool { return true },
		nil,
	))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	validateSystemStatusContract(t, rec.Body.Bytes())
	require.Contains(t, rec.Body.String(), `"build_version":"v1.2.3"`)
	require.Contains(t, rec.Body.String(), `"database":{"available":true}`)
	require.Contains(t, rec.Body.String(), `"schema":{"version":2}`)
	require.Contains(
		t,
		rec.Body.String(),
		`"ldap":{"configured":true,"last_success":null,"last_error_code":null}`,
	)
	require.Contains(t, rec.Body.String(), `"worker":{"ready":true}`)
	require.Contains(t, rec.Body.String(), `"queue":{"length":0}`)
	require.Contains(
		t,
		rec.Body.String(),
		`"scheduler":{"desired_revision":1,"applied_revision":0,"state":"pending"`,
	)
	require.Contains(
		t,
		rec.Body.String(),
		`"connections":{"source":"db","count":1}`,
	)

	for _, private := range []string{ldapHost, ldapDN, ldapPass, connName, connHost, connPass, dsn} {
		require.NotContains(t, rec.Body.String(), private)
	}
}

func validateSystemStatusContract(t *testing.T, data []byte) {
	t.Helper()

	var spec struct {
		Components struct {
			Schemas map[string]any `yaml:"schemas"`
		} `yaml:"components"`
	}

	require.NoError(t, yaml.Unmarshal(openapi.Spec, &spec))
	require.Contains(t, spec.Components.Schemas, "SystemStatus")

	const schemaURL = "https://example.test/system-status.schema.json"

	compiler := jsonschema.NewCompiler()
	require.NoError(
		t,
		compiler.AddResource(
			schemaURL,
			spec.Components.Schemas["SystemStatus"],
		),
	)

	schema, err := compiler.Compile(schemaURL)
	require.NoError(t, err)

	payload, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	require.NoError(t, err)
	require.NoError(t, schema.Validate(payload))
}

func systemStatusResponse(
	sessions auth.SessionDB,
	collector *status.Collector,
) *httptest.ResponseRecorder {
	log := slog.New(slog.DiscardHandler)
	deps := testLK(log)

	deps.Sessions = auth.NewSessions(sessions)
	deps.SystemStatus = handlers.SystemStatus(collector, log)

	server := New(
		&Config{MaxBodyBytes: 1024}, &lk.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log), deps, log,
	)
	req := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/lk/system/status",
		http.NoBody,
	)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: gateTok})

	rec := httptest.NewRecorder()
	server.srv.Handler.ServeHTTP(rec, req)

	return rec
}
