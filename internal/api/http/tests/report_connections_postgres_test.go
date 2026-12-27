package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresConnectionDraftScope(t *testing.T) {
	t.Parallel()

	admin, editor, _ := newConnectionFixture(t)

	const input = `{"name":"Sales","kind":"http","properties":{"base_url":"https://example.test","auth":"bearer"},"secrets":{"token":"secret-value"}}`

	draft := editor

	draft.headers = http.Header{"X-Report-Draft": {uuid.NewString()}}
	admin.headers = draft.headers

	path, _, created := draft.createHTTPConnection(t, input)
	require.NotContains(t, created.Body.String(), "secret-value")

	key := "@report:" + strings.TrimPrefix(path, "/connections/")
	for _, caller := range []sharedEntityFixture{editor, admin} {
		caller.call(t, "GET", path, "", "", 404)
		caller.call(t, "POST", path+"/test", "", "", 404)
		caller.call(t, "GET", path+"/access", "", "", 404)

		rec := caller.call(t, "GET", "/dictionaries", "", "", 200)
		require.NotContains(t, rec.Body.String(), key)
	}

	rec := draft.call(t, "GET", "/dictionaries", "", "", 200)
	require.Contains(t, rec.Body.String(), key)
	require.Contains(t, rec.Body.String(), `"display_name":"Sales"`)
	require.NotContains(t, rec.Body.String(), "example.test")

	body := strings.Replace(
		reportWriteBody,
		`"properties":{"card_uuid":"https://example.test/data"}`,
		`"connection":"`+key+`","properties":{}`,
		1,
	)
	editor.call(t, "POST", "/reports/validate", body, "", 422)
	editor.call(t, "POST", "/reports", reportWriteBody, "", 201)

	_, err := editor.pool.Exec(
		t.Context(),
		"update report_connections set active_at=now()-interval '23 hours'",
	)
	require.NoError(t, err)
	draft.call(t, "POST", "/reports", body, "", 409)

	var refreshed bool

	require.NoError(
		t,
		editor.pool.QueryRow(t.Context(), "select active_at > now()-interval '5 minutes' from report_connections").
			Scan(&refreshed),
	)
	require.True(t, refreshed)

	body = strings.ReplaceAll(body, "Sales", "Sales2")

	report := draft.call(t, "POST", "/reports", body, "", 201)
	require.NotContains(t, report.Body.String(), "secret-value")

	route := strings.TrimPrefix(report.Header().Get("Location"), "/api/v1")
	tag := report.Header().Get("ETag")

	draft.call(t, "GET", path, "", "", 404)

	owner := editor

	owner.headers = http.Header{}
	owner.headers.Set("X-Report-Id", strings.TrimPrefix(route, "/reports/"))
	owner.call(t, "GET", path, "", "", 200)
	owner.call(t, "POST", "/reports/validate", body, "", 422)
	owner.call(t, "POST", route+"/validate", body, "", 200)
	editor.call(t, "POST", route+"/copy", `{"name":"Clone"}`, tag, 422)

	personal, _, _ := editor.createHTTPConnection(t, input)
	clone := editor.call(
		t,
		"POST",
		route+"/copy",
		fmt.Sprintf(
			`{"name":"Clone","connection_replacements":{%q:"Sales"}}`,
			key,
		),
		tag,
		201,
	)
	require.NotContains(t, clone.Body.String(), key)
	require.Contains(t, clone.Body.String(), `"connection":"Sales"`)

	abandoned, _, _ := draft.createHTTPConnection(t, input)
	admin.call(t, "DELETE", "/connections/draft", "", "", 204)
	draft.call(t, "GET", abandoned, "", "", 200)
	draft.call(t, "DELETE", "/connections/draft", "", "", 204)
	draft.call(t, "GET", abandoned, "", "", 404)
	owner.call(t, "GET", path, "", "", 200)

	archive := editor.call(t, "POST", route+"/archive", `{}`, tag, 200)

	admin.headers = nil
	admin.call(
		t,
		"DELETE",
		route,
		`{"confirm":true}`,
		archive.Header().Get("ETag"),
		204,
	)
	owner.call(t, "GET", path, "", "", 404)
	editor.call(t, "GET", personal, "", "", 200)

	var remaining int

	require.NoError(
		t,
		editor.pool.QueryRow(t.Context(), "select count(*) from connections where name=$1", key).
			Scan(&remaining),
	)
	require.Zero(t, remaining)
}

func TestPostgresLocalPrometheusDependency(t *testing.T) {
	t.Parallel()

	admin, _, _ := newConnectionFixture(t)
	path, tag, _ := admin.createHTTPConnection(
		t,
		`{"name":"ops","kind":"grafana","properties":{"url":"https://grafana.example"},"secrets":{"token":"test"}}`,
	)
	draft := admin

	draft.headers = http.Header{"X-Report-Draft": {uuid.NewString()}}

	prom, _, _ := draft.createHTTPConnection(
		t,
		`{"name":"prom","kind":"prometheus","properties":{"grafana":"ops","datasource_uid":"data"}}`,
	)
	blocked := admin.call(t, "DELETE", path, "", tag, 409)
	require.NotContains(
		t,
		blocked.Body.String(),
		strings.TrimPrefix(prom, "/connections/"),
	)
	draft.call(t, "DELETE", "/connections/draft", "", "", 204)
	admin.call(t, "DELETE", path, "", tag, 204)
}
