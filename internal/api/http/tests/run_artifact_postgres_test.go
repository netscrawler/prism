package tests

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/export/layout"
	"prism/internal/pipeline"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresRunArtifactDownload(t *testing.T) {
	fixture := newWebRunFixture(t, 2)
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
	runURL := accepted.Header().Get(httplib.Location)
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
	checkJournalArtifacts(t, fixture, owner, "/api/v1/runs", url)
	checkJournalArtifacts(t, fixture, other, runURL, "")
	checkJournalArtifacts(t, fixture, other, "/api/v1/runs", "")
	readArtifact(t, fixture, other, url, http.StatusNotFound, "not_found")
	readArtifact(t, fixture, owner, unknown, http.StatusNotFound, "not_found")

	for range 2 {
		response := readArtifact(t, fixture, owner, url, http.StatusOK, "")
		require.Equal(
			t,
			"application/pdf",
			response.Header().Get(httplib.ContentType),
		)
		require.Equal(
			t,
			"nosniff",
			response.Header().Get(httplib.XContentTypeOptions),
		)

		verb, params, err := mime.ParseMediaType(
			response.Header().Get(httplib.ContentDisposition),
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

	const reportsPath = "/api/v1/reports"

	page := readArtifact(t, fixture, owner, reportsPath, http.StatusOK, "")
	validateOpenAPIResponse(t, "GET "+reportsPath, page)
	require.Contains(t, page.Body.String(), `"total":1`)
	require.Contains(t, page.Body.String(), report.String())

	execArtifactSQL(
		t,
		fixture,
		"update reports set everyone_mask = 0 where id = $1",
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
		"update reports set everyone_mask = 7 where id = $1",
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

func TestPostgresRunArtifactRevokesPrivilegedModesOnDowngrade(t *testing.T) {
	fixture := newWebRunFixture(t, 1)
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
		runURL := "/api/v1/runs/" + runID.String()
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
	fixture *webRunFixture,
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
	request.Header.Set(httplib.Authorization, "Bearer "+token)

	response := httptest.NewRecorder()
	fixture.mux.ServeHTTP(response, request)
	require.Equal(t, status, response.Code, response.Body.String())
	require.Equal(t, "no-store", response.Header().Get(httplib.CacheControl))

	if code != "" {
		require.Contains(t, response.Body.String(), `"error":"`+code+`"`)
	}

	return response
}

func checkJournalArtifacts(
	t *testing.T,
	fixture *webRunFixture,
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

	if path == "/api/v1/runs" {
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
	fixture *webRunFixture,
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

func execArtifactSQL(
	t *testing.T,
	f *webRunFixture,
	query string,
	args ...any,
) {
	t.Helper()

	_, err := f.pool.Exec(t.Context(), query, args...)
	require.NoError(t, err)
}

func TestPostgresDraftArtifactsWithoutReport(t *testing.T) {
	f := newWebRunFixture(t, 1)
	author, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleAdmin)
	id := uuid.New()
	execArtifactSQL(
		t,
		f,
		"insert into runs(id,kind,state,author_id) values ($1,'test','partial',$2)",
		id,
		author,
	)

	file := publishTestArtifact(t, f, id)
	run := "/api/v1/runs/" + id.String()
	url := run + "/artifacts/" + file.String()
	checkJournalArtifacts(t, f, owner, run, url)
	checkJournalArtifacts(t, f, other, run, "")
	readArtifact(t, f, other, url, http.StatusNotFound, "not_found")
	readArtifact(t, f, owner, url, http.StatusOK, "")
	execArtifactSQL(
		t,
		f,
		"update artifacts set expires_at = now() where id = $1",
		file,
	)
	readArtifact(t, f, owner, url, http.StatusGone, "result_expired")
	require.Contains(
		t,
		readArtifact(t, f, owner, run, http.StatusOK, "").Body.String(),
		`"artifacts_expired":true`,
	)
	require.NotContains(
		t,
		readArtifact(t, f, other, run, http.StatusOK, "").Body.String(),
		`"artifacts_expired":true`,
	)
	execArtifactSQL(
		t,
		f,
		"update accounts set role = 'viewer' where id = $1",
		author,
	)
	readArtifact(t, f, owner, url, http.StatusNotFound, "not_found")
	readArtifact(t, f, owner, run, http.StatusNotFound, "not_found")
}

func TestPostgresDraftExecution(t *testing.T) {
	f, snapshots := newPreviewFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleAdmin)
	accepted := f.draft(
		t,
		owner,
		uuid.NewString(),
		`{"mode":"test","dsl":`+testDraftDSL+`}`,
		http.StatusAccepted,
		"",
	)
	run := accepted.Header().Get(httplib.Location)

	startTestPreviewExecutor(t, f, snapshots)
	require.Eventually(t, func() bool {
		body := readTestPreview(f, owner, run).Body.String()

		return !strings.Contains(body, `"state":"queued"`) &&
			!strings.Contains(body, `"state":"running"`)
	}, 8*time.Second, 25*time.Millisecond)

	body := readArtifact(t, f, owner, run, http.StatusOK, "").Body
	require.Contains(t, body.String(), `"state":"succeeded"`)
	require.Contains(t, body.String(), `"document_source":"draft"`)
	require.Contains(t, body.String(), `"draft_dsl"`)
	require.NotContains(t, body.String(), "SELECT")

	var result struct {
		Tables []struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
			Node string    `json:"export_node"`
		} `json:"result_tables"`
		Artifacts []struct {
			Format string `json:"format"`
			URL    string `json:"download_url"`
			Name   string `json:"name"`
		} `json:"artifacts"`
	}

	require.NoError(t, json.Unmarshal(body.Bytes(), &result))
	require.Len(t, result.Artifacts, 2)

	foreign := readArtifact(t, f, other, run, http.StatusOK, "").Body.String()
	require.Len(t, result.Tables, 1)

	tab := result.Tables[0]
	require.Equal(t, "out", tab.Node)
	require.Equal(t, "pg", tab.Name)
	require.NotContains(t, foreign, "result_tables")
	readArtifact(
		t,
		f,
		owner,
		run+"/artifacts/"+tab.ID.String(),
		http.StatusNotFound,
		"not_found",
	)

	formats := make([]string, 0, len(result.Artifacts))

	for _, file := range result.Artifacts {
		require.NotContains(t, foreign, file.Name)

		formats = append(formats, file.Format)

		response := readArtifact(t, f, owner, file.URL, http.StatusOK, "")

		if file.Format == "html" {
			require.Len(
				t,
				strings.Fields(
					response.Header().Get(httplib.XPrismChartHashes),
				),
				2,
			)
		}
	}

	require.ElementsMatch(t, []string{"csv", "html"}, formats)

	execArtifactSQL(
		t,
		f,
		"update artifacts set expires_at=now() where id=$1",
		tab.ID,
	)
	require.NotContains(
		t,
		readArtifact(t, f, owner, run, http.StatusOK, "").Body.String(),
		"result_tables",
	)

	var isolated bool

	require.NoError(t, f.pool.QueryRow(t.Context(), `
		select (select count(*) from runs) = 1 and not exists(select from reports)
		and not exists(select from dashboard_versions) and not exists(select from delivery_intents)
		and not exists(select from dedup_state)`).Scan(&isolated))
	require.True(t, isolated)
}

func TestPostgresArtifactOutputNames(t *testing.T) {
	f := newWebRunFixture(t, 1)
	author, owner := f.account(t, auth.RoleEditor)
	_, other := f.account(t, auth.RoleAdmin)
	id := uuid.New()
	execArtifactSQL(
		t,
		f,
		"insert into runs(id,kind,state,author_id) values ($1,'test','succeeded',$2)",
		id,
		author,
	)

	files := make([]pipeline.Artifact, 0, 2)

	for _, node := range []string{"short", "snk_report"} {
		files = append(files, pipeline.Artifact{
			NodeID: node, Format: layout.FormatHTML, Name: "ReviewDraft.html",
			ContentType: "text/html", Bytes: []byte("<p>" + node + "</p>"),
		})
	}

	require.NoError(
		t,
		f.artifacts.Publish(t.Context(), id, files, time.Now().Add(time.Hour)),
	)

	run := "/api/v1/runs/" + id.String()
	checkJournalArtifacts(t, f, other, run, "")

	var result struct {
		Artifacts []struct {
			Node string `json:"export_node"`
			Name string `json:"name"`
			URL  string `json:"download_url"`
		} `json:"artifacts"`
	}

	body := readArtifact(t, f, owner, run, http.StatusOK, "").Body
	require.NoError(t, json.Unmarshal(body.Bytes(), &result))
	require.Len(t, result.Artifacts, 2)

	for _, file := range result.Artifacts {
		require.Equal(t, file.Node+"-ReviewDraft.html", file.Name)
		readArtifact(t, f, other, file.URL, http.StatusNotFound, "not_found")

		response := readArtifact(t, f, owner, file.URL, http.StatusOK, "")
		_, params, err := mime.ParseMediaType(
			response.Header().Get(httplib.ContentDisposition),
		)
		require.NoError(t, err)
		require.Equal(t, file.Name, params["filename"])
		require.Equal(t, "<p>"+file.Node+"</p>", response.Body.String())
	}
}
