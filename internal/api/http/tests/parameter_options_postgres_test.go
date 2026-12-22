package tests

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"prism/internal/api/http/common"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/store"

	"github.com/stretchr/testify/require"
)

func TestPostgresParameterOptions(t *testing.T) {
	f := newWebRunFixture(t, 2)
	owner, _ := f.account(t, auth.RoleViewer)
	_, token := f.account(t, auth.RoleViewer)
	base := optionsReportPath(t, f)
	path := base + "/params/region/options"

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
		r.Header.Set(httplib.ContentType, "application/json")
		headers(r)

		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, r)
		require.Equal(t, status, rec.Code, rec.Body.String())

		return rec
	}
	withToken := func(r *http.Request) {
		r.Header.Set(httplib.Authorization, "Bearer "+token)
	}

	forbidden := request(
		http.MethodGet,
		path,
		"",
		http.StatusForbidden,
		func(r *http.Request) {
			r.AddCookie(common.SessionCookie(session, false))
		},
	)
	require.Contains(t, forbidden.Body.String(), "csrf_failed")
	require.Empty(t, forbidden.Header().Get(httplib.ContentDisposition))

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
			r.AddCookie(common.SessionCookie(session, false))
			r.Header.Set(httplib.XCSRFToken, csrf)
		},
	)
	require.JSONEq(t, `{"values":["Moscow","Omsk"]}`, response.Body.String())
	require.Equal(t, "no-store", response.Header().Get(httplib.CacheControl))
	require.Equal(
		t,
		"inline",
		response.Header().Get(httplib.ContentDisposition),
	)

	cached := request(http.MethodGet, path, "", http.StatusOK, withToken)
	require.JSONEq(t, response.Body.String(), cached.Body.String())

	require.Equal(t, 1, f.viewCount(t))
}

func optionsReportPath(t *testing.T, f *webRunFixture) string {
	t.Helper()

	report := f.report(t, "html", true, false)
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

	return "/api/v1/reports/" + report.String()
}
