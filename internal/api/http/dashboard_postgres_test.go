package http

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

// TestPostgresDashboardVersions проверяет доступ viewer к версиям по правам на отчёт.
func TestPostgresDashboardVersions(t *testing.T) {
	const (
		html   = "<h1>Системный дашборд</h1>"
		hash   = "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
		period = `{"from":"2026-12-15T00:00:00Z","to":"2026-12-16T00:00:00Z","timezone":"UTC","preset":"yesterday"}`
		params = `{"region":"msk","total":2}`
	)

	f := newWebRunFixture(t, 1)
	_, token := f.account(t, auth.RoleViewer)
	report := f.report(t, "html", true, false)
	otherReport := f.report(t, "html", true, false)
	cronRun, manualRun := uuid.New(), uuid.New()
	_, err := f.pool.Exec(t.Context(), `
		insert into runs (id,kind,state,report_id)
		values ($1,'cron','succeeded',$3), ($2,'manual','succeeded',$3)
	`, cronRun, manualRun, report)
	require.NoError(t, err)

	version := sqlcgen.InsertDashboardVersionParams{
		ReportID:     pgtype.UUID{Bytes: report, Valid: true},
		NodeID:       "out",
		RunID:        pgtype.UUID{Bytes: cronRun, Valid: true},
		Period:       []byte(period),
		Params:       []byte(params),
		ScriptHashes: []string{hash},
		ClickMap:     []byte("{}"),
		Defaults:     true,
	}
	require.NoError(
		t,
		f.artifacts.PublishDashboard(t.Context(), version, []byte(html)),
	)

	version.RunID = pgtype.UUID{Bytes: manualRun, Valid: true}
	version.Period = nil
	version.Params = []byte("{}")
	version.Defaults = false
	require.NoError(
		t,
		f.artifacts.PublishDashboard(
			t.Context(),
			version,
			[]byte("<h1>Ручной дашборд</h1>"),
		),
	)

	_, err = f.pool.Exec(t.Context(), `
		update dashboard_versions
		set created_at = case when run_id = $1 then '2026-12-16T01:00:00Z'::timestamptz
		                      else '2026-12-16T02:00:00Z'::timestamptz end
	`, cronRun)
	require.NoError(t, err)

	get := func(path string, status int) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			"/api/v1"+path,
			nil,
		)
		req.Header.Set("Authorization", "Bearer "+token)

		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())

		return rec
	}

	reportPath := "/reports/" + report.String() + "/dashboards/"
	listPath := reportPath + "out/versions"
	versionPath := listPath + "/" + cronRun.String()
	emptyListPath := "/reports/" + otherReport.String() + "/dashboards/out/versions"
	require.JSONEq(t, "[]", get(emptyListPath, http.StatusOK).Body.String())

	list := get(listPath, http.StatusOK)
	require.JSONEq(t, fmt.Sprintf(`[
		{"run_id": %q, "created_at": "2026-12-16T02:00:00Z", "period": null, "params": {}},
		{"run_id": %q, "created_at": "2026-12-16T01:00:00Z", "period": %s, "params": %s}
	]`, manualRun, cronRun, period, params), list.Body.String())

	saved := get(versionPath, http.StatusOK)
	require.True(t, strings.HasPrefix(saved.Body.String(), html))
	require.Contains(t, saved.Body.String(), "window.parent.postMessage")
	require.Equal(t, "text/html", saved.Header().Get("Content-Type"))
	require.Contains(
		t,
		saved.Header().Get("Content-Security-Policy"),
		"script-src '"+hash+"'",
	)
	require.Equal(t, "inline", saved.Header().Get("Content-Disposition"))
	require.NotContains(
		t,
		get("/runs", http.StatusOK).Body.String(),
		cronRun.String(),
	)
	get("/runs/"+cronRun.String(), http.StatusNotFound)
	get("/templates", http.StatusNotFound)
	get(emptyListPath+"/"+cronRun.String(), http.StatusNotFound)
	get(reportPath+"other/versions/"+cronRun.String(), http.StatusNotFound)
	get(reportPath+"out%00/versions", http.StatusNotFound)
	get(reportPath+"out%00/versions/"+cronRun.String(), http.StatusNotFound)
	get(listPath+"/"+uuid.NewString(), http.StatusNotFound)
	require.JSONEq(
		t,
		"[]",
		get(reportPath+"other/versions", http.StatusOK).Body.String(),
	)

	// После удаления файла метаданные могут ещё оставаться в БД.
	require.NoError(
		t,
		os.Remove(
			filepath.Join(
				f.artifactPath,
				"dashboards",
				report.String(),
				"out",
				manualRun.String()+".html",
			),
		),
	)
	get(listPath+"/"+manualRun.String(), http.StatusNotFound)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set all_access = false where id = $1",
		report,
	)
	require.NoError(t, err)
	get(listPath, http.StatusNotFound)
	get(versionPath, http.StatusNotFound)
}
