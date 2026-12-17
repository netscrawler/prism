package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresRunJournalDeliveries(t *testing.T) {
	fixture := newWebRunFixture(t, 10)
	viewer, viewerToken := fixture.account(t, auth.RoleViewer)
	_, editorToken := fixture.account(t, auth.RoleEditor)
	_, adminToken := fixture.account(t, auth.RoleAdmin)
	report := fixture.report(t, "csv", true, false)
	run, oldRun := uuid.New(), uuid.New()
	artifact := uuid.New()
	_, err := fixture.pool.Exec(t.Context(), `
		insert into runs (id,kind,state,author_id,report_id,error_code,error_message)
		values ($1,'web','running',$3,$4,null,null),
		       ($2,'web','failed',$3,$4,'delivery_failed','private_run_error')
	`, run, oldRun, viewer, report)
	require.NoError(t, err)

	started := time.Date(2026, 12, 16, 8, 0, 0, 0, time.UTC)
	deliveries := []struct {
		state, target, safeTarget string
		errorCode, safeError      string
	}{
		{
			"pending",
			`{"channel":"tg","chat_id":"-9223372036854775808","thread_id":7,"token":"private_bot_token"}`,
			`{"channel":"tg","chat_id":"-9223372036854775808","thread_id":7}`,
			"private_unrecognized_code",
			"null",
		},
		{
			"sent", `{"channel":"email","addresses":["ops@example.org"]}`,
			`{"channel":"email","addresses":["ops@example.org"]}`, "", "null",
		},
		{
			"failed",
			`{"channel":"smb","addresses":["reports/team"]}`,
			`{"channel":"smb","addresses":["reports/team"]}`,
			"delivery_failed",
			`"delivery_failed"`,
		},
		{
			"unknown",
			`{"channel":"max","chat_id":"42"}`,
			`{"channel":"max","chat_id":"42"}`,
			"delivery_unknown",
			`"delivery_unknown"`,
		},
	}

	want := make([]string, 0, len(deliveries))

	for i, entry := range deliveries {
		id := uuid.New()
		created := started.Add(time.Duration(i) * time.Second)
		updated := created.Add(time.Minute)

		_, err = fixture.pool.Exec(t.Context(), `
			insert into delivery_intents (
			    id, run_id, recipient_id, target, artifact_ids, state, external_ids,
			    error_code, created_at, updated_at
			)
			values ($1,$2,17,$3,array[$4::uuid],$5,'["private_external_id"]',
			        nullif($6,''),$7,$8)
		`, id, run, entry.target, artifact, entry.state, entry.errorCode, created, updated)
		require.NoError(t, err)

		want = append(want, fmt.Sprintf(`{
			"id":%q,"state":%q,"target":%s,"artifact_ids":[%q],
			"created_at":%q,"updated_at":%q,"error_code":%s
		}`, id, entry.state, entry.safeTarget, artifact, created.Format(time.RFC3339),
			updated.Format(time.RFC3339), entry.safeError))
	}

	read := func(token, suffix string) map[string]json.RawMessage {
		req := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/api/v1/runs"+suffix, nil,
		)
		req.Header.Set("Authorization", "Bearer "+token)

		rec := httptest.NewRecorder()
		fixture.mux.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NotContains(t, rec.Body.String(), "private_")

		operation := "GET /api/v1/runs"
		if suffix != "" {
			operation += "/{id}"
		}

		validateOpenAPIResponse(t, operation, rec)

		var body map[string]json.RawMessage

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))

		return body
	}

	for _, token := range []string{editorToken, adminToken} {
		detail := read(token, "/"+run.String())

		var got []json.RawMessage

		require.NoError(t, json.Unmarshal(detail["deliveries"], &got))
		require.Len(t, got, len(want))

		for i, row := range got {
			require.JSONEq(t, want[i], string(row))
		}

		list := read(token, "")
		require.NotContains(t, string(list["items"]), `"deliveries"`)
		require.NotContains(t, string(list["items"]), "ops@example.org")
	}

	detail := read(viewerToken, "/"+run.String())
	require.NotContains(t, detail, "deliveries")
	require.NotContains(
		t,
		string(read(viewerToken, "")["items"]),
		"ops@example.org",
	)

	old := read(editorToken, "/"+oldRun.String())
	require.JSONEq(t, "[]", string(old["deliveries"]))
	require.Contains(t, string(old["error"]), `"code":"delivery_failed"`)

	cleanup, obligation := uuid.New(), uuid.New()

	_, err = fixture.pool.Exec(t.Context(), `
		insert into runs (id,kind,state,snapshot,error_code)
		values ($1,'cleanup','failed',jsonb_build_object('cleanup_obligation_id',$2::uuid),'cleanup_failed')
	`, cleanup, obligation)
	require.NoError(t, err)

	cleanupDetail := read(editorToken, "/"+cleanup.String())
	require.JSONEq(
		t,
		fmt.Sprintf("%q", obligation),
		string(cleanupDetail["cleanup_obligation_id"]),
	)
	require.Contains(
		t,
		string(cleanupDetail["error"]),
		`"code":"cleanup_failed"`,
	)
	require.NotContains(t, old, "cleanup_obligation_id")

	_, err = fixture.pool.Exec(t.Context(), `
		update runs set state = 'interrupted', error_code = 'delivery_unknown' where id = $1
	`, run)
	require.NoError(t, err)
	require.Contains(
		t,
		string(read(viewerToken, "/"+run.String())["error"]),
		`"code":"delivery_unknown"`,
	)
}

func TestPostgresRunJournalHidesExpiredRowsBeforeCleanup(t *testing.T) {
	fixture := newWebRunFixture(t, 10)
	admin, token := fixture.account(t, auth.RoleAdmin)
	report := fixture.report(t, "csv", true, false)
	expired, fresh, active := uuid.New(), uuid.New(), uuid.New()

	_, err := fixture.pool.Exec(t.Context(), `
		insert into runs (id, kind, state, author_id, report_id, created_at, finished_at)
		values ($1, 'telegram', 'failed', $4, $5, now() - interval '2 years', now() - interval '2 years'),
		       ($2, 'telegram', 'failed', $4, $5, now() - interval '2 years', now()),
		       ($3, 'telegram', 'running', $4, $5, now() - interval '2 years', now() - interval '2 years')
	`, expired, fresh, active, admin, report)
	require.NoError(t, err)

	liveArtifact, expiredArtifact := uuid.New(), uuid.New()

	_, err = fixture.pool.Exec(t.Context(), `
		insert into artifacts (id, run_id, export_node, format, name, content_type, size_bytes, expires_at)
		values ($1, $3, 'out', 'csv', 'old-run.csv', 'text/csv', 10, now() + interval '1 hour'),
		       ($2, $4, 'out', 'csv', 'expired.csv', 'text/csv', 10, now() - interval '1 hour')
	`, liveArtifact, expiredArtifact, expired, fresh)
	require.NoError(t, err)

	get := func(suffix string) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(), http.MethodGet, "/api/v1/runs"+suffix, http.NoBody,
		)
		req.Header.Set("Authorization", "Bearer "+token)

		rec := httptest.NewRecorder()
		fixture.mux.ServeHTTP(rec, req)

		return rec
	}

	list := get("")
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.Contains(t, list.Body.String(), `"total":2`)
	require.Contains(t, list.Body.String(), fresh.String())
	require.Contains(t, list.Body.String(), active.String())
	require.NotContains(t, list.Body.String(), expired.String())
	require.Equal(t, http.StatusNotFound, get("/"+expired.String()).Code)

	require.Equal(
		t,
		http.StatusNotFound,
		get("/"+expired.String()+"/artifacts/"+liveArtifact.String()).Code,
	)

	gone := get("/" + fresh.String() + "/artifacts/" + expiredArtifact.String())
	require.Equal(t, http.StatusGone, gone.Code, gone.Body.String())
	require.Contains(t, gone.Body.String(), `"error":"result_expired"`)

	botRuns, err := store.NewRunStore(fixture.pool, 0).
		List(t.Context(), report.String(), 10)
	require.NoError(t, err)
	require.Len(t, botRuns, 2)

	for _, run := range botRuns {
		require.Contains(t, []uuid.UUID{fresh, active}, run.ID)
	}

	var remains bool

	require.NoError(t, fixture.pool.QueryRow(t.Context(),
		"select exists(select 1 from runs where id=$1)", expired,
	).Scan(&remains))
	require.True(t, remains)
}

func TestPostgresRunJournalVisibility(t *testing.T) {
	fixture := newWebRunFixture(t, 10)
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

	const journal = "/api/v1/runs"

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

	presetOnly := insert(&viewer, &report, "telegram")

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
