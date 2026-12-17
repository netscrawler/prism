package http

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"support_bot/internal/api/http/authmw"
	"support_bot/internal/auth"
	"support_bot/internal/store"

	"github.com/stretchr/testify/require"
)

func TestPostgresLKParameterOptions(t *testing.T) {
	f := newLKRunFixture(t, 2)
	owner, _ := f.account(t, auth.RoleViewer)
	_, token := f.account(t, auth.RoleViewer)
	report := f.report(t, "html", true, false)
	base := fmt.Sprintf("/api/v1/lk/reports/%s", report)
	path := base + "/params/region/options"

	_, err := f.pool.Exec(t.Context(), `
		update reports set dsl = '{
			"schema_version": 2, "name": "options", "title": "Options", "evaluation": "false",
			"live": {"enabled": true},
			"parameters": [
				{"name": "region", "type": "string", "required": true,
				 "options_from": {"node": "cities", "field": "city"}}
			],
			"nodes": [
				{"id": "cities", "component": "xf.sql",
				 "properties": {"sql": "SELECT city FROM (VALUES (''Omsk''), (''Moscow''), (''Omsk'')) AS cities(city)"}},
				{"id": "out", "component": "snk.report", "inputs": ["cities"],
				 "properties": {"title": "Cities", "formats": ["html"], "layout": {
					 "page": {"orientation": "portrait"},
					 "rows": [{"blocks": [{"id": "cities", "type": "table", "w": 12, "table": "cities"}]}]
				 }}}
			]
		}'::json where id = $1`, report)
	require.NoError(t, err)

	session, csrf, err := f.sessions.Create(
		t.Context(),
		auth.Account{
			ID:     owner,
			Login:  "test-" + owner.String(),
			Source: "local",
			Role:   auth.RoleViewer,
		},
		"",
		netip.MustParseAddr("127.0.0.1"),
		"options test",
	)
	require.NoError(t, err)

	request := func(method, path, body string, status int, headers func(*http.Request)) *httptest.ResponseRecorder {
		t.Helper()

		r := httptest.NewRequestWithContext(
			t.Context(),
			method,
			path,
			strings.NewReader(body),
		)
		r.Header.Set("Content-Type", "application/json")
		headers(r)

		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, r)
		require.Equal(t, status, rec.Code, rec.Body.String())

		return rec
	}
	withToken := func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
	}

	forbidden := request(
		http.MethodGet,
		path,
		"",
		http.StatusForbidden,
		func(r *http.Request) {
			r.AddCookie(authmw.SessionCookie(session, false))
		},
	)
	require.Contains(t, forbidden.Body.String(), "csrf_failed")
	require.Empty(t, forbidden.Header().Get("Content-Disposition"))

	request(
		http.MethodGet,
		base+"/params/unknown/options",
		"",
		http.StatusNotFound,
		withToken,
	)

	invalid := request(
		http.MethodPost,
		base+"/dashboards/out/live",
		`{"params":{"region":5}}`,
		http.StatusUnprocessableEntity,
		withToken,
	)
	require.Contains(t, invalid.Body.String(), "param_type")

	startTestPreviewExecutor(t, f, store.RunSnapshots{})

	response := request(
		http.MethodGet,
		path,
		"",
		http.StatusOK,
		func(r *http.Request) {
			r.AddCookie(authmw.SessionCookie(session, false))
			r.Header.Set("X-Csrf-Token", csrf)
		},
	)
	require.JSONEq(t, `{"values":["Moscow","Omsk"]}`, response.Body.String())
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, "inline", response.Header().Get("Content-Disposition"))

	cached := request(http.MethodGet, path, "", http.StatusOK, withToken)
	require.JSONEq(t, response.Body.String(), cached.Body.String())

	var runs int

	require.NoError(t, f.pool.QueryRow(
		t.Context(),
		"select count(*) from runs where report_id=$1 and kind='view'",
		report,
	).Scan(&runs))
	require.Equal(t, 1, runs)
}
