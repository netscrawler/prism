package http

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/export/layout"
	"support_bot/internal/pipeline"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresLKRunArtifactDownload(t *testing.T) {
	fixture := newLKRunFixture(t, 2)
	_, owner := fixture.account(t, auth.RoleViewer)
	_, other := fixture.account(t, auth.RoleEditor)
	report := fixture.report(t, "pdf", true, false)
	accepted := fixture.request(
		t,
		report,
		owner,
		"artifact-download-key",
		`{"mode":"file","report_revision":1}`,
		http.StatusAccepted,
		"",
	)
	runID := acceptedRunID(t, accepted)
	runURL := accepted.Header().Get("Location")
	unknown := runURL + "/artifacts/" + uuid.NewString()

	readArtifact(
		t,
		fixture,
		owner,
		unknown,
		http.StatusConflict,
		"result_not_ready",
	)
	readArtifact(t, fixture, other, unknown, http.StatusNotFound, "not_found")

	fileID := publishTestArtifact(t, fixture, runID)
	url := runURL + "/artifacts/" + fileID.String()

	execArtifactSQL(
		t,
		fixture,
		"update runs set state = 'running' where id = $1",
		runID,
	)
	readArtifact(
		t,
		fixture,
		owner,
		url,
		http.StatusConflict,
		"result_not_ready",
	)
	checkJournalArtifacts(t, fixture, owner, runURL, "")

	execArtifactSQL(
		t,
		fixture,
		"update runs set state = 'succeeded' where id = $1",
		runID,
	)
	checkJournalArtifacts(t, fixture, owner, runURL, url)
	checkJournalArtifacts(t, fixture, owner, "/api/v1/lk/runs", url)
	checkJournalArtifacts(t, fixture, other, runURL, "")
	checkJournalArtifacts(t, fixture, other, "/api/v1/lk/runs", "")
	readArtifact(t, fixture, other, url, http.StatusNotFound, "not_found")
	readArtifact(t, fixture, owner, unknown, http.StatusNotFound, "not_found")

	for range 2 {
		response := readArtifact(t, fixture, owner, url, http.StatusOK, "")
		require.Equal(
			t,
			"application/pdf",
			response.Header().Get("Content-Type"),
		)
		require.Equal(
			t,
			"nosniff",
			response.Header().Get("X-Content-Type-Options"),
		)

		verb, params, err := mime.ParseMediaType(
			response.Header().Get("Content-Disposition"),
		)
		require.NoError(t, err)
		require.Equal(t, "attachment", verb)
		require.Equal(t, "Отчёт.pdf", params["filename"])
		require.Equal(t, "%PDF-test", response.Body.String())
	}

	var count int

	require.NoError(
		t,
		fixture.pool.QueryRow(t.Context(), "select count(*) from runs").
			Scan(&count),
	)
	require.Equal(t, 1, count)

	const reportsPath = "/api/v1/lk/reports"

	page := readArtifact(t, fixture, owner, reportsPath, http.StatusOK, "")
	validateOpenAPIResponse(t, "GET "+reportsPath, page)
	require.Contains(t, page.Body.String(), `"total":1`)
	require.Contains(t, page.Body.String(), report.String())

	execArtifactSQL(
		t,
		fixture,
		"update reports set all_access = false where id = $1",
		report,
	)
	readArtifact(t, fixture, owner, url, http.StatusNotFound, "not_found")
	readArtifact(t, fixture, owner, runURL, http.StatusNotFound, "not_found")
	readArtifact(
		t,
		fixture,
		owner,
		reportsPath+"/"+report.String(),
		http.StatusNotFound,
		"not_found",
	)

	page = readArtifact(t, fixture, owner, reportsPath, http.StatusOK, "")
	require.JSONEq(t, `{"items":[],"total":0}`, page.Body.String())

	execArtifactSQL(
		t,
		fixture,
		"update reports set all_access = true where id = $1",
		report,
	)

	require.NoError(t, os.Remove(filepath.Join(
		fixture.artifactPath, "artifacts", runID.String(), fileID.String(),
	)))
	readArtifact(t, fixture, owner, url, http.StatusGone, "result_unavailable")

	execArtifactSQL(
		t,
		fixture,
		"update artifacts set expires_at = now() where id = $1",
		fileID,
	)
	checkJournalArtifacts(t, fixture, owner, runURL, "")
	readArtifact(t, fixture, owner, url, http.StatusGone, "result_expired")
	readArtifact(t, fixture, other, url, http.StatusNotFound, "not_found")

	_, err := fixture.artifacts.Cleanup(t.Context())
	require.NoError(t, err)
	readArtifact(t, fixture, owner, url, http.StatusNotFound, "not_found")
}

func TestPostgresLKRunArtifactRevokesPrivilegedModesOnDowngrade(t *testing.T) {
	fixture := newLKRunFixture(t, 1)
	editor, token := fixture.account(t, auth.RoleEditor)
	_, admin := fixture.account(t, auth.RoleAdmin)
	report := fixture.report(t, "pdf", true, false)
	urls := make(map[string]string)

	for _, kind := range []string{"test", "manual"} {
		runID := uuid.New()
		execArtifactSQL(t, fixture, `
			insert into runs (id,kind,state,author_id,report_id)
			values ($1,$2,'partial',$3,$4)
		`, runID, kind, editor, report)

		fileID := publishTestArtifact(t, fixture, runID)
		runURL := "/api/v1/lk/runs/" + runID.String()
		url := runURL + "/artifacts/" + fileID.String()

		urls[runURL] = url
		readArtifact(t, fixture, token, url, http.StatusOK, "")
		readArtifact(t, fixture, admin, url, http.StatusNotFound, "not_found")
		checkJournalArtifacts(t, fixture, token, runURL, url)
		checkJournalArtifacts(t, fixture, admin, runURL, "")
	}

	execArtifactSQL(
		t,
		fixture,
		"update reports set archived = true where id = $1",
		report,
	)

	for runURL, url := range urls {
		readArtifact(t, fixture, token, url, http.StatusNotFound, "not_found")
		checkJournalArtifacts(t, fixture, token, runURL, "")
	}

	execArtifactSQL(
		t,
		fixture,
		"update reports set archived = false where id = $1",
		report,
	)
	execArtifactSQL(
		t,
		fixture,
		"update accounts set role = 'viewer' where id = $1",
		editor,
	)

	for runURL, url := range urls {
		readArtifact(t, fixture, token, url, http.StatusNotFound, "not_found")
		readArtifact(
			t,
			fixture,
			token,
			runURL,
			http.StatusNotFound,
			"not_found",
		)
	}

	execArtifactSQL(
		t,
		fixture,
		"update accounts set role = 'editor' where id = $1",
		editor,
	)
	execArtifactSQL(t, fixture, "delete from reports where id = $1", report)

	for runURL, url := range urls {
		readArtifact(t, fixture, token, url, http.StatusNotFound, "not_found")
		checkJournalArtifacts(t, fixture, token, runURL, "")
	}
}

func readArtifact(
	t *testing.T,
	fixture *lkRunFixture,
	token, path string,
	status int,
	code string,
) *httptest.ResponseRecorder {
	t.Helper()

	request := httptest.NewRequestWithContext(
		t.Context(),
		http.MethodGet,
		path,
		nil,
	)
	request.Header.Set("Authorization", "Bearer "+token)

	response := httptest.NewRecorder()
	fixture.mux.ServeHTTP(response, request)
	require.Equal(t, status, response.Code, response.Body.String())
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))

	if code != "" {
		require.Contains(t, response.Body.String(), `"error":"`+code+`"`)
	}

	return response
}

func checkJournalArtifacts(
	t *testing.T,
	fixture *lkRunFixture,
	token, path, downloadURL string,
) {
	t.Helper()

	body := readArtifact(
		t,
		fixture,
		token,
		path,
		http.StatusOK,
		"",
	).Body.Bytes()

	type entry struct {
		Artifacts []map[string]any `json:"artifacts"`
	}

	var journals []entry

	if path == "/api/v1/lk/runs" {
		var page struct {
			Items []entry `json:"items"`
			Total int     `json:"total"`
		}

		require.NoError(t, json.Unmarshal(body, &page))
		require.Equal(t, 1, page.Total)

		journals = page.Items
	} else {
		journals = make([]entry, 1)
		require.NoError(t, json.Unmarshal(body, &journals[0]))
	}

	require.Len(t, journals, 1)

	files := journals[0].Artifacts
	require.NotNil(t, files)

	if downloadURL == "" {
		require.Empty(t, files)

		return
	}

	require.Len(t, files, 1)
	require.Len(t, files[0], 8)
	require.Subset(t, files[0], map[string]any{
		"export_node":  "out",
		"format":       "pdf",
		"name":         "Отчёт.pdf",
		"content_type": "application/pdf",
		"size_bytes":   float64(len("%PDF-test")),
		"download_url": downloadURL,
	})

	id, err := uuid.Parse(files[0]["id"].(string))
	require.NoError(t, err)
	require.Contains(t, downloadURL, id.String())

	expires, err := time.Parse(
		time.RFC3339Nano,
		files[0]["expires_at"].(string),
	)
	require.NoError(t, err)
	require.Equal(t, time.UTC, expires.Location())
}

func publishTestArtifact(
	t *testing.T,
	fixture *lkRunFixture,
	runID uuid.UUID,
) uuid.UUID {
	t.Helper()

	files := []pipeline.Artifact{{
		NodeID: "out", Format: layout.FormatPDF, Name: "Отчёт.pdf",
		ContentType: "application/pdf", Bytes: []byte("%PDF-test"),
	}}
	require.NoError(
		t,
		fixture.artifacts.Publish(
			t.Context(),
			runID,
			files,
			time.Now().Add(time.Hour),
		),
	)

	var id uuid.UUID

	require.NoError(t, fixture.pool.QueryRow(t.Context(),
		"select id from artifacts where run_id = $1", runID,
	).Scan(&id))

	return id
}

func execArtifactSQL(t *testing.T, f *lkRunFixture, query string, args ...any) {
	t.Helper()

	_, err := f.pool.Exec(t.Context(), query, args...)
	require.NoError(t, err)
}
