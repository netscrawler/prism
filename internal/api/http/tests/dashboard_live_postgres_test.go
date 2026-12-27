package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/export"
	"prism/internal/export/layout"
	"prism/internal/pipeline"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresLiveDashboard(t *testing.T) {
	const (
		html = "<h1>Живой дашборд</h1>"
		hash = "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
	)

	f := newWebRunFixture(t, 1)
	_, token := f.account(t, auth.RoleViewer)
	_, otherToken := f.account(t, auth.RoleViewer)
	report := f.report(t, "html", true, false)
	base := fmt.Sprintf("/api/v1/reports/%s/dashboards/out", report)
	livePath := base + "/live"
	request := func(method, path, token, body string, status int) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(),
			method,
			path,
			strings.NewReader(body),
		)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")

		rec := httptest.NewRecorder()
		f.mux.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, rec.Body.String())

		return rec
	}

	disabled := request(
		http.MethodPost,
		livePath,
		token,
		"{}",
		http.StatusConflict,
	)
	require.Contains(t, disabled.Body.String(), "live_disabled")

	_, err := f.pool.Exec(t.Context(), `
		update reports set dsl = (dsl::jsonb || '{"live":{"enabled":true}}'::jsonb)::json
		where id = $1
	`, report)
	require.NoError(t, err)

	invalid := request(
		http.MethodPost,
		livePath,
		token,
		`{"params":{"unexpected":1}}`,
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, invalid.Body.String(), "param_unknown")
	request(
		http.MethodPost,
		strings.Replace(livePath, "/out/", "/unknown/", 1),
		token,
		"{}",
		http.StatusNotFound,
	)

	oldRunID := uuid.New()
	require.NoError(
		t,
		f.artifacts.PublishDashboard(
			t.Context(),
			sqlcgen.InsertDashboardVersionParams{
				ReportID: pgtype.UUID{Bytes: report, Valid: true},
				NodeID:   "out",
				RunID:    pgtype.UUID{Bytes: oldRunID, Valid: true},
				Params: []byte(
					"{}",
				),
				ClickMap:     []byte("{}"),
				ScriptHashes: []string{},
			},
			[]byte("<h1>Последняя версия</h1>"),
		),
	)

	accepted := request(
		http.MethodPost,
		livePath,
		token,
		"{}",
		http.StatusAccepted,
	)

	first := acceptedView(t, accepted)
	require.NotEqual(t, uuid.Nil, first.RunID)

	runPath := "/api/v1/runs/" + first.RunID.String()
	status := request(http.MethodGet, runPath, token, "", http.StatusOK)
	require.Contains(t, status.Body.String(), `"mode":"view"`)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"status":"refreshing","run_id":%q,"wait_id":%q,"result_url":%q}`,
			first.RunID, first.WaitID,
			base+"/versions/"+oldRunID.String(),
		),
		accepted.Body.String(),
	)

	joined := request(
		http.MethodPost,
		livePath,
		otherToken,
		"{}",
		http.StatusAccepted,
	)
	second := acceptedView(t, joined)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"status":"refreshing","wait_id":%q,"result_url":%q}`,
			second.WaitID,
			base+"/versions/"+oldRunID.String(),
		),
		joined.Body.String(),
	)

	fullReport := f.report(t, "html", true, false)

	_, err = f.pool.Exec(t.Context(), `
		update reports set dsl = (dsl::jsonb || '{"live":{"enabled":true}}'::jsonb)::json
		where id = $1
	`, fullReport)
	require.NoError(t, err)

	full := request(
		http.MethodPost,
		fmt.Sprintf("/api/v1/reports/%s/dashboards/out/live", fullReport),
		otherToken,
		"{}",
		http.StatusTooManyRequests,
	)
	require.Equal(t, "5", full.Header().Get("Retry-After"))

	claimed, err := f.queue.Claim(t.Context(), time.Now)
	require.NoError(t, err)
	require.Equal(t, first.RunID, uuid.UUID(claimed.ID.Bytes))

	artifactID := uuid.New()
	file := export.Artifact{
		Format:      layout.FormatHTML,
		Name:        "live.html",
		ContentType: "text/html",
		Bytes:       []byte(html),
	}
	require.NoError(
		t,
		f.artifacts.Publish(t.Context(), first.RunID, []pipeline.Artifact{
			{
				ID:       artifactID,
				RunID:    first.RunID,
				NodeID:   "out",
				Artifact: file,
			},
		}, time.Now()),
	)
	require.NoError(
		t,
		db.ExecTx(t.Context(), f.pool, func(q *sqlcgen.Queries) error {
			finished := pgtype.Timestamptz{Time: time.Now(), Valid: true}
			if _, finishErr := q.FinishRunningRun(
				t.Context(),
				sqlcgen.FinishRunningRunParams{
					ID: claimed.ID, FinishedAt: finished, State: "succeeded",
				},
			); finishErr != nil {
				return finishErr
			}

			_, publishErr := q.PublishLiveResult(
				t.Context(),
				sqlcgen.PublishLiveResultParams{
					RunID: claimed.ID, Finished: finished,
					ArtifactID:   pgtype.UUID{Bytes: artifactID, Valid: true},
					ScriptHashes: []string{hash}, ClickMap: []byte("{}"),
				},
			)

			return publishErr
		}),
	)

	f.ready = false

	ready := request(http.MethodPost, livePath, otherToken, "{}", http.StatusOK)

	var cached dto.DashboardLiveResponse

	require.NoError(t, json.Unmarshal(ready.Body.Bytes(), &cached))
	require.True(t, strings.HasPrefix(cached.ResultURL, livePath+"/"))
	require.NotContains(t, cached.ResultURL, first.RunID.String())
	require.Equal(t, "ready", cached.Status)
	require.EqualValues(t, 1, cached.Revision)
	require.False(t, cached.GeneratedAt.IsZero())
	require.True(t, *cached.Cached)

	status = f.viewStatus(
		t,
		"/api/v1/reports/"+report.String(),
		otherToken,
		second.WaitID,
	)
	require.Equal(t, http.StatusOK, status.Code)

	var waited dto.DashboardLiveResponse

	require.NoError(t, json.Unmarshal(status.Body.Bytes(), &waited))
	require.False(t, *waited.Cached)

	cached.Cached = waited.Cached
	require.Equal(t, cached, waited)

	opened := request(
		http.MethodGet,
		cached.ResultURL,
		otherToken,
		"",
		http.StatusOK,
	)
	require.Equal(t, html, opened.Body.String())
	require.Equal(t, "text/html", opened.Header().Get("Content-Type"))
	require.Equal(t, "no-store", opened.Header().Get("Cache-Control"))
	require.Contains(
		t,
		opened.Header().Get("Content-Security-Policy"),
		"script-src '"+hash+"'",
	)
	request(
		http.MethodGet,
		strings.Replace(cached.ResultURL, "/out/", "/unknown/", 1),
		otherToken,
		"",
		http.StatusNotFound,
	)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set everyone_mask=2 where id=$1",
		report,
	)
	require.NoError(t, err)
	request(
		http.MethodGet,
		cached.ResultURL,
		otherToken,
		"",
		http.StatusNotFound,
	)
	request(http.MethodGet, cached.ResultURL, token, "", http.StatusOK)

	status = f.viewStatus(
		t,
		"/api/v1/reports/"+report.String(),
		otherToken,
		second.WaitID,
	)
	require.Equal(t, http.StatusNotFound, status.Code)
	request(
		http.MethodPost,
		livePath,
		otherToken,
		"{}",
		http.StatusServiceUnavailable,
	)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set everyone_mask=1 where id=$1",
		report,
	)
	require.NoError(t, err)
	request(http.MethodGet, cached.ResultURL, otherToken, "", http.StatusOK)
	request(http.MethodPost, livePath, otherToken, "{}", http.StatusForbidden)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set revision = revision + 1 where id = $1",
		report,
	)
	require.NoError(t, err)
	request(
		http.MethodGet,
		cached.ResultURL,
		otherToken,
		"",
		http.StatusNotFound,
	)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set revision = revision - 1, everyone_mask = 0 where id = $1",
		report,
	)
	require.NoError(t, err)
	request(http.MethodPost, livePath, otherToken, "{}", http.StatusNotFound)
	request(
		http.MethodGet,
		cached.ResultURL,
		otherToken,
		"",
		http.StatusNotFound,
	)
}
