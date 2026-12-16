package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"support_bot/internal/auth"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresLKRunJournalVisibility(t *testing.T) {
	fixture := newLKRunFixture(t, 10)
	viewer, viewerToken := fixture.account(t, auth.RoleViewer)
	editor, editorToken := fixture.account(t, auth.RoleEditor)
	other, _ := fixture.account(t, auth.RoleEditor)
	report := fixture.report(t, "csv", true, false)

	const snapshot = `{
		"dsl":{"title":"Saved title","nodes":[{"sql":"SELECT private_data"}]},
		"report_version":2,"file_only":true,
		"period":{"from":"2026-12-15T21:00:00Z","to":"2026-12-16T21:00:00Z","timezone":"Europe/Moscow","preset":"today"}
	}`

	insert := func(author, reportID *uuid.UUID, kind string) uuid.UUID {
		id := uuid.New()
		_, err := fixture.pool.Exec(t.Context(), `
			insert into runs (id,kind,state,author_id,report_id,report_revision,created_at,
				error_code,error_message,snapshot)
			values ($1,$2,'failed',$3,$4,3,'2026-12-16 02:00:00+03',
				'sql_failed','SELECT private_payload',$5)
		`, id, kind, author, reportID, snapshot)
		require.NoError(t, err)

		return id
	}

	own := insert(&viewer, &report, "web")
	theirs := insert(&other, &report, "web")
	test := insert(&editor, &report, "test")
	manual := insert(&editor, &report, "manual")
	preview := insert(&editor, nil, "preview")
	otherPreview := insert(&other, nil, "preview")
	authorlessPreview := insert(nil, nil, "preview")
	_, err := fixture.pool.Exec(t.Context(), `
		insert into run_node_telemetry (run_id,node_id,component,state,duration_ms,tables,artifacts,code,message)
		values ($1,'node','xf.sql','failed',3,'[]','[]','sql_failed','SELECT private_node')
	`, own)
	require.NoError(t, err)

	const journal = "/api/v1/lk/runs"

	read := func(token, suffix string, status int) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			journal+suffix,
			nil,
		)
		req.Header.Set("Authorization", "Bearer "+token)

		rec := httptest.NewRecorder()
		fixture.mux.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private_")

		return rec
	}

	view := read(viewerToken, "/"+own.String(), http.StatusOK)

	var viewerBody map[string]any

	require.NoError(t, json.Unmarshal(view.Body.Bytes(), &viewerBody))
	require.Len(t, viewerBody, 12)
	require.Equal(t, "file", viewerBody["mode"])
	require.Equal(t, "Saved title", viewerBody["report_title"])
	require.Equal(t, "2026-12-15T23:00:00Z", viewerBody["created_at"])
	require.Equal(t, map[string]any{
		"from": "2026-12-15T21:00:00Z", "to": "2026-12-16T21:00:00Z",
		"timezone": "Europe/Moscow", "preset": "today",
	}, viewerBody["period"])
	require.Equal(t, []any{}, viewerBody["artifacts"])
	require.Subset(t, viewerBody["error"], map[string]any{
		"code": "sql_failed", "request_id": view.Header().Get("X-Request-ID"),
	})

	for _, field := range []string{"actor_id", "nodes", "report_revision", "type"} {
		require.NotContains(t, viewerBody, field)
	}

	for _, id := range []uuid.UUID{theirs, test, manual, preview} {
		read(viewerToken, "/"+id.String(), http.StatusNotFound)
	}

	count := func(token, query string, total, items int) {
		var page struct {
			Total int               `json:"total"`
			Items []json.RawMessage `json:"items"`
		}

		rec := read(token, query, http.StatusOK)
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &page))
		require.Equal(t, total, page.Total)
		require.NotNil(t, page.Items)
		require.Len(t, page.Items, items)
	}
	count(viewerToken, "", 1, 1)
	count(viewerToken, "?actor_id="+other.String(), 0, 0)
	count(
		viewerToken,
		"?report_id="+report.String()+"&type=web&state=failed&offset=2",
		1,
		0,
	)
	count(
		viewerToken,
		"?from=2026-12-15T23:00:00Z&to=2026-12-16T00:00:00Z",
		1,
		1,
	)
	count(viewerToken, "?to=2026-12-15T23:00:00Z", 0, 0)
	count(viewerToken, "?to=2026-12-15T23:00:00.000000001Z", 1, 1)
	count(viewerToken, "?from=2026-12-15T23:00:00.000000001Z", 0, 0)
	read(viewerToken, "?type=web&type=manual", http.StatusBadRequest)
	read(viewerToken, "?q=", http.StatusBadRequest)

	count(editorToken, "?type=preview", 1, 1)
	read(editorToken, "/"+preview.String(), http.StatusOK)
	read(editorToken, "/"+otherPreview.String(), http.StatusNotFound)
	read(editorToken, "/"+authorlessPreview.String(), http.StatusNotFound)

	full := read(editorToken, "/"+own.String(), http.StatusOK).Body.String()
	require.Contains(t, full, `"type":"web"`)
	require.Contains(t, full, `"report_version":2`)
	require.Contains(t, full, `"node_id":"node"`)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update runs set state = 'running' where id = $1",
		own,
	)
	require.NoError(t, err)

	full = read(editorToken, "/"+own.String(), http.StatusOK).Body.String()
	require.Contains(t, full, `"nodes":[]`)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update accounts set role = 'viewer' where id = $1",
		editor,
	)
	require.NoError(t, err)
	read(editorToken, "/"+test.String(), http.StatusNotFound)
	read(editorToken, "/"+manual.String(), http.StatusNotFound)
	count(editorToken, "", 0, 0)

	presetOnly := insert(&viewer, &report, "lk")

	_, err = fixture.pool.Exec(
		t.Context(),
		"update runs set snapshot = '{\"period\":\"today\"}' where id = $1",
		presetOnly,
	)
	require.NoError(t, err)

	readPreset := read(viewerToken, "/"+presetOnly.String(), http.StatusOK)
	require.Contains(t, readPreset.Body.String(), `"period":null`)
	count(viewerToken, "", 2, 2)

	_, err = fixture.pool.Exec(
		t.Context(),
		"update reports set all_access = false where id = $1",
		report,
	)
	require.NoError(t, err)
	read(viewerToken, "/"+own.String(), http.StatusNotFound)
	read(viewerToken, "/"+presetOnly.String(), http.StatusNotFound)
	count(viewerToken, "", 0, 0)
}
