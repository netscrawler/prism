package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/lk"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestEditorDictionaries(t *testing.T) {
	t.Parallel()

	const (
		dsn = "postgres://alice:private-password@db.example/orders"
		url = "https://private.example/api"
	)

	for _, mode := range []connection.Mode{connection.ConfigMode, connection.DBMode} {
		t.Run(string(mode), func(t *testing.T) {
			t.Parallel()

			pool, err := pgxmock.NewPool()
			require.NoError(t, err)
			t.Cleanup(pool.Close)

			var count int64

			if mode == connection.DBMode {
				count = 2
			}

			pool.ExpectQuery("select count").
				WillReturnRows(pgxmock.NewRows([]string{"total", "has_secrets"}).AddRow(count, false))

			log := slog.New(slog.DiscardHandler)
			queries := sqlcgen.New(pool)
			source, err := connection.NewProvider(
				t.Context(),
				[]connection.Entry{
					{
						Name:   "orders",
						Kind:   connection.Postgres,
						Config: connection.PostgresConfig{DSN: dsn},
					},
					{
						Name:   "inventory",
						Kind:   connection.HTTP,
						Config: connection.HTTPConfig{BaseURL: url},
					},
				},
				queries,
				nil,
				log,
			)
			require.NoError(t, err)

			call := editorContractClient(
				pool,
				handlers.NewEditorContractsHandler(source, queries, log),
			)
			lookupSessionRole(pool, auth.RoleEditor, false)

			if mode == connection.DBMode {
				pool.ExpectQuery("select name, kind from connections order by name, kind").
					WillReturnRows(pgxmock.NewRows([]string{"name", "kind"}).
						AddRow("inventory", "http").
						AddRow("orders", "postgres"))
			}

			pool.ExpectQuery("select array").
				WillReturnRows(pgxmock.NewRows([]string{"recipients", "chats", "crons", "scripts", "secrets"}).
					AddRow([]string{"finance"}, []string{"Operations"}, []string{"weekly"}, []string{"join"}, []string{"token"}),
				)

			rec := call("/api/v1/lk/dictionaries")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.JSONEq(t, `{
				"connections": [{"name": "inventory", "kind": "http"}, {"name": "orders", "kind": "postgres"}],
				"export_formats": ["csv", "html", "pdf", "png", "text", "xlsx"],
				"recipient_types": ["email", "tg", "smb", "max"],
				"period_presets": ["today", "yesterday", "week", "month"],
				"recipients": ["finance"], "chats": ["Operations"], "crons": ["weekly"],
				"scripts": ["join"], "secrets": ["token"]
			}`, rec.Body.String())
			require.NoError(t, pool.ExpectationsWereMet())
		})
	}
}

func TestEditorComponents(t *testing.T) {
	t.Parallel()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	log := slog.New(slog.DiscardHandler)
	call := editorContractClient(
		pool,
		handlers.NewEditorContractsHandler(nil, nil, log),
	)
	lookupSessionRole(pool, auth.RoleEditor, false)

	rec := call("/api/v1/lk/components")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	var catalog []struct {
		Name       string          `json:"name"`
		Properties json.RawMessage `json:"properties_schema"`
		Inputs     json.RawMessage `json:"inputs"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &catalog))

	names := make([]string, 0, len(catalog))
	for _, entry := range catalog {
		names = append(names, entry.Name)
		if entry.Name == "xf.sql" {
			require.Contains(t, string(entry.Properties), `"sql"`)
			require.JSONEq(
				t,
				`{"min":1,"max":-1,"ordered":false}`,
				string(entry.Inputs),
			)
		}
	}

	require.ElementsMatch(t, []string{
		"src.appmetrica",
		"src.grafana_alerts",
		"src.http",
		"src.jira",
		"src.metabase",
		"src.postgres",
		"src.prometheus",
		"src.zabbix",
		"xf.lua",
		"xf.sql",
		"qa.assert",
		"snk.report",
	}, names)
	require.NoError(t, pool.ExpectationsWereMet())
}

func editorContractClient(
	pool pgxmock.PgxPoolIface,
	editor *handlers.EditorContractsHandler,
) func(string) *httptest.ResponseRecorder {
	log := slog.New(slog.DiscardHandler)
	deps := testLK(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.EditorContracts = editor

	srv := New(
		&Config{MaxBodyBytes: 1024}, &lk.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log), deps, log,
	)

	return func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, http.NoBody)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: gateTok})

		rec := httptest.NewRecorder()
		srv.srv.Handler.ServeHTTP(rec, req)

		return rec
	}
}
