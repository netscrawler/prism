package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestOutputView(t *testing.T) {
	f := newWebRunFixture(t, 1)
	_, viewer := f.account(t, auth.RoleViewer)
	_, editor := f.account(t, auth.RoleEditor)
	_, admin := f.account(t, auth.RoleAdmin)
	report := f.report(t, "pdf", true, false)
	base := "/api/v1/reports/" + report.String()
	path := base + "/outputs/out/view"

	const body = `{"report_revision":1}`

	exec := func(sql string) {
		t.Helper()

		_, err := f.pool.Exec(t.Context(), sql, report)
		require.NoError(t, err)
	}
	exec(
		`update reports set dsl='{"schema_version":2,"title":"Budget","evaluation":"true","dedup":true,
 "nodes":[{"id":"orders","output":"orders","component":"xf.sql","properties":{"sql":"select 7 as value"}},
 {"id":"out","component":"snk.report","inputs":["orders"],"properties":{"title":"Budget","formats":["pdf"],
 "layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"orders","type":"table","w":12,"table":"orders"}]}]}}}]}' where id=$1`,
	)
	exec(`insert into dedup_state(report_id,hash) values ($1,'unchanged')`)
	f.postRun(t, path, viewer, "", "{}", 400, "bad_request")
	f.postRun(
		t,
		path,
		viewer,
		"",
		`{"report_revision":2}`,
		409,
		"view_revision_changed",
	)
	f.postRun(
		t,
		path,
		viewer,
		"",
		`{"report_revision":1,"params":{"x":1}}`,
		422,
		"validation_failed",
	)
	f.postRun(
		t,
		base+"/dashboards/out/live",
		viewer,
		"",
		"{}",
		409,
		"live_disabled",
	)
	exec("update reports set everyone_mask=1 where id=$1")
	require.JSONEq(
		t,
		`{"status":"unavailable"}`,
		f.postRun(t, path, viewer, "", body, 200, "").Body.String(),
	)
	require.Zero(t, f.viewCount(t))
	exec("update reports set everyone_mask=7 where id=$1")

	first := acceptedView(t, f.postRun(t, path, viewer, "", body, 202, ""))
	second := acceptedView(t, f.postRun(t, path, editor, "", body, 202, ""))
	require.NotEqual(t, first.WaitID, second.WaitID)
	require.Equal(t, uuid.Nil, second.RunID)
	require.Equal(t, 404, f.viewStatus(t, base, viewer, second.WaitID).Code)

	other := f.report(t, "png", true, false)
	full := f.postRun(
		t,
		"/api/v1/reports/"+other.String()+"/outputs/out/view",
		admin,
		"",
		body,
		429,
		"queue_full",
	)
	require.Equal(t, "5", full.Header().Get("Retry-After"))
	require.Equal(t, 1, f.viewCount(t))
	startTestPreviewExecutor(t, f, store.RunSnapshots{})

	var rec *httptest.ResponseRecorder

	require.Eventually(t, func() bool {
		rec = f.viewStatus(t, base, editor, second.WaitID)

		return rec.Code != 202
	}, 15*time.Second, 100*time.Millisecond)
	require.Equal(t, 200, rec.Code, rec.Body.String())

	var ready dto.DashboardLiveResponse

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ready))
	require.False(t, *ready.Cached)
	require.True(t, strings.HasPrefix(ready.ResultURL, path+"/"))
	require.False(t, ready.GeneratedAt.IsZero())

	get := func(token, url string, code int) {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			url,
			nil,
		)
		req.Header.Set("Authorization", "Bearer "+token)

		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, req)
		require.Equal(t, code, w.Code)

		if code == 200 {
			require.Contains(t, w.Body.String(), "Budget")
			require.NotEmpty(t, w.Header().Get("Content-Security-Policy"))
			require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		}
	}
	get(viewer, ready.ResultURL, 200)
	get(
		viewer,
		strings.Replace(
			ready.ResultURL,
			"outputs/out/view",
			"dashboards/out/live",
			1,
		),
		404,
	)

	cached := func(token string, revision int) {
		t.Helper()

		res := f.postRun(
			t,
			path,
			token,
			"",
			fmt.Sprintf(`{"report_revision":%d}`, revision),
			200,
			"",
		)

		var hit dto.DashboardLiveResponse

		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &hit))
		require.True(t, *hit.Cached)

		hit.Cached = ready.Cached
		require.Equal(t, ready, hit)
		require.Equal(t, 1, f.viewCount(t))
	}
	cached(viewer, 1)
	exec("update reports set everyone_mask=0 where id=$1")
	get(viewer, ready.ResultURL, 404)
	require.Equal(t, 404, f.viewStatus(t, base, editor, second.WaitID).Code)
	f.postRun(t, path, viewer, "", body, 404, "not_found")
	exec("update reports set everyone_mask=1 where id=$1")
	cached(viewer, 1)
	exec(
		"update reports set everyone_mask=7,active=false,revision=2 where id=$1",
	)
	get(viewer, ready.ResultURL, 404)
	cached(editor, 2)
	get(editor, ready.ResultURL, 200)
	exec("update reports set archived=true,revision=3 where id=$1")
	cached(admin, 3)

	var (
		file      uuid.UUID
		untouched bool
	)

	require.NoError(t, f.pool.QueryRow(t.Context(), `
 select artifact_id, expires_at-created_at=interval '70 minutes'
 and not exists(select from delivery_intents) and not exists(select from dashboard_versions)
 and (select hash='unchanged' from dedup_state where report_id=$1)
 from live_results where report_id=$1`, report).Scan(&file, &untouched))
	require.True(t, untouched)
	require.NoError(
		t,
		os.Remove(
			filepath.Join(
				f.artifactPath,
				"artifacts",
				first.RunID.String(),
				file.String(),
			),
		),
	)
	get(admin, ready.ResultURL, 404)
	require.JSONEq(
		t,
		`{"status":"unavailable"}`,
		f.postRun(
			t,
			path,
			admin,
			"",
			`{"report_revision":3}`,
			200,
			"",
		).Body.String(),
	)
	require.Equal(t, 1, f.viewCount(t))
	exec("update reports set archived=false,active=true,revision=1 where id=$1")

	replacement := acceptedView(
		t,
		f.postRun(t, path, viewer, "", body, 202, ""),
	)
	require.Eventually(t, func() bool {
		return f.viewStatus(t, base, viewer, replacement.WaitID).Code == 200
	}, 15*time.Second, 100*time.Millisecond)
	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select artifact_id from live_results where run_id=$1", replacement.RunID).
			Scan(&file),
	)
	require.NoError(
		t,
		os.Remove(
			filepath.Join(
				f.artifactPath,
				"artifacts",
				replacement.RunID.String(),
				file.String(),
			),
		),
	)
	f.postRun(t, path, viewer, "", body, 202, "")
	require.Equal(t, 3, f.viewCount(t))
}

func TestOutputViewMatchesHistory(t *testing.T) {
	f := newWebRunFixture(t, 2)
	_, token := f.account(t, auth.RoleViewer)
	report := f.report(t, "html", true, false)
	_, updateErr := f.pool.Exec(
		t.Context(),
		`update reports set dsl = (dsl::jsonb || '{"uses_period":false}'::jsonb)::json where id=$1`,
		report,
	)
	require.NoError(t, updateErr)

	base := "/api/v1/reports/" + report.String()
	path := base + "/outputs/out/view"
	run := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into runs(id,report_id,report_revision,kind,state) values ($1,$2,1,'cron','succeeded')`,
		run,
		report,
	)
	require.NoError(t, err)
	require.NoError(
		t,
		f.artifacts.PublishDashboard(
			t.Context(),
			sqlcgen.InsertDashboardVersionParams{
				ReportID: pgtype.UUID{
					Bytes: report,
					Valid: true,
				},
				NodeID:       "out",
				RunID:        pgtype.UUID{Bytes: run, Valid: true},
				Params:       []byte("{}"),
				ClickMap:     []byte("{}"),
				ScriptHashes: []string{},
			},
			[]byte("<p>saved</p>"),
		),
	)

	_, err = f.pool.Exec(t.Context(), "delete from runs where id=$1", run)
	require.NoError(t, err)

	rec := f.postRun(t, path, token, "", `{"report_revision":1}`, 200, "")
	require.Contains(
		t,
		rec.Body.String(),
		base+"/dashboards/out/versions/"+run.String(),
	)
	require.Zero(t, f.viewCount(t))

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set revision=2 where id=$1",
		report,
	)
	require.NoError(t, err)
	f.postRun(t, path, token, "", `{"report_revision":2}`, 202, "")
	require.Equal(t, 1, f.viewCount(t))
}
