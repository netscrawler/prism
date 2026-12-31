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

	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/exploration"
	"prism/internal/export/table"
	"prism/internal/pipeline"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	explorationSessions = "/api/v1/exploration-sessions"
	executeTable        = "POST " + explorationSessions + "/{session_id}/execute"
)

type explorationCall func(authClient, string, string, string, int) *httptest.ResponseRecorder

func (call explorationCall) open(
	t *testing.T,
	client authClient,
) (string, func(string, int) string) {
	t.Helper()

	rec := call(
		client,
		http.MethodPost,
		explorationSessions,
		"",
		http.StatusCreated,
	)

	var session struct {
		ID uuid.UUID `json:"id"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &session))

	url := explorationSessions + "/" + session.ID.String()

	return url, func(body string, status int) string {
		t.Helper()

		response := call(client, http.MethodPost, url+"/execute", body, status)
		validateOpenAPIResponse(t, executeTable, response)

		return response.Body.String()
	}
}

func TestPostgresExplorationDataset(t *testing.T) {
	t.Parallel()

	const body = `{"name":"Sales","definition":{"schema_version":2,
		"cache":{"ttl_seconds":60,"on_error":"last_success","max_age_seconds":3600},
		"parameters":[{"name":"amount","type":"integer","default":4}],
		"nodes":[` + datasetSource + `,
		{"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select amount as total from orders, _params"}}],
		"outputs":[{"node":"sales","table":"sales","columns":[{"name":"total","type":"integer"}]}]}}`

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, token := f.account(t, auth.RoleViewer)
	user := authClient{bearer: token}
	conn := f.datasetConnection(t, ownerID)
	path, tag := f.createDataset(t, owner, body)
	f.call(
		t,
		owner,
		http.MethodPut,
		path+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)
	f.call(t, owner, http.MethodPost, path+"/publish", "", tag, 200)

	var call explorationCall = newAuthCallWithServices(t, f.pool, nil, f.datasets, nil)

	session, execute := call.open(t, user)
	input := fmt.Sprintf(
		`{"kind":"dataset","dataset_id":%q,"version":1,"table":"sales"}`,
		strings.TrimPrefix(path, datasetPath+"/"),
	)
	execute(input, 404)

	_, err := f.pool.Exec(t.Context(), `
		insert into dataset_grants(dataset_id,level) select id,'use' from datasets;
		update exploration_limits set limits=limits || '{"rows":1}'`)
	require.NoError(t, err)

	for _, invalid := range []string{
		`"schema":null`, `"run_id":null`, `"dataset_params":null`,
		`"dataset_params":{"amount":"invalid"}`, `"dataset_params":{"unknown":1}`,
	} {
		execute(strings.Replace(input, "{", "{"+invalid+",", 1), 400)
	}

	execute(strings.Replace(input, `"version":1,`, "", 1), 400)
	execute(strings.Replace(input, "sales", "orders", 1), 400)
	execute(strings.Replace(input, `"version":1`, `"version":2`, 1), 404)

	withDefault := execute(input, 200)
	require.Contains(t, withDefault, `"rows":[[4]]`)

	bound := strings.Replace(input, "{", `{"dataset_params":{"amount":7},`, 1)
	rec := execute(bound, 200)
	require.Contains(t, rec, `"rows":[[7]]`)
	call(user, http.MethodPost, session+"/resume?export=true", "", 200)

	var result exploration.Result

	require.NoError(t, json.Unmarshal([]byte(rec), &result))

	sql := fmt.Sprintf(
		`{"kind":"duckdb","sql":"select total from %s"}`,
		result.Name,
	)
	require.Contains(
		t,
		call(user, http.MethodPost, session+"/sql", sql, 200).Body.String(),
		`"rows":[[7]]`,
	)

	const history = "/api/v1/exploration-history"

	list := func() []exploration.Execution {
		t.Helper()

		rec := call(user, http.MethodGet, history, "", 200)

		var entries []exploration.Execution

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &entries))
		require.GreaterOrEqual(t, len(entries), 2)

		return entries[:2]
	}

	entries := list()
	require.JSONEq(t, `{"amount":7}`, string(entries[1].DatasetParams))

	for _, entry := range entries {
		require.True(t, entry.Available)
	}

	_, err = f.pool.Exec(
		t.Context(),
		"update dataset_connections set approved=false",
	)
	require.NoError(t, err)

	for _, entry := range list() {
		require.False(t, entry.Available)
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			404,
		)
	}

	call(user, http.MethodPost, session+"/sql", sql, 404)
	execute(bound, 404)

	_, err = f.pool.Exec(
		t.Context(),
		"update dataset_connections set approved=true",
	)
	require.NoError(t, err)

	for _, entry := range entries {
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			200,
		)
	}

	_, err = f.pool.Exec(t.Context(), `
		update dataset_results set created_at = now() - interval '2 minutes';
		alter table dataset_results add constraint unavailable check (false) not valid`)
	require.NoError(t, err)
	require.Contains(t, execute(bound, 200), pipeline.DatasetStaleWarning)

	_, err = f.pool.Exec(t.Context(), "delete from dataset_grants")
	require.NoError(t, err)
	execute(bound, 404)
	call(user, http.MethodPost, session+"/resume?export=true", "", 404)
	call(user, http.MethodPost, session+"/sql", sql, 404)

	for _, entry := range entries {
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			404,
		)
	}
}

func TestPostgresExplorationRun(t *testing.T) {
	t.Parallel()

	f := newWebRunFixture(t, 2)
	_, token := f.account(t, auth.RoleViewer)
	_, otherToken := f.account(t, auth.RoleAdmin)
	user, other := authClient{bearer: token}, authClient{bearer: otherToken}
	report := f.report(t, "pdf", true, false)
	run := acceptedRunID(
		t,
		f.request(
			t,
			report,
			token,
			"explore-run-table",
			`{"mode":"file","report_revision":1}`,
			202,
			"",
		),
	)

	data := &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
		Rows:    [][]any{{int64(9007199254740993)}, {nil}},
	}
	tab, err := artifact.NewTable(t.Context(), "out", "orders", data, 1024)
	require.NoError(t, err)
	require.NoError(
		t,
		f.artifacts.Publish(
			t.Context(),
			run,
			[]pipeline.Artifact{tab},
			time.Now().Add(time.Hour),
		),
	)
	execArtifactSQL(t, f, `update runs set state='succeeded' where id=$1`, run)

	var call explorationCall = newAuthCallWithServices(t, f.pool, nil, nil, f.artifacts)

	_, execute := call.open(t, user)
	input := fmt.Sprintf(
		`{"kind":"run","run_id":%q,"artifact_id":%q,"table":"orders"}`,
		run,
		tab.ID,
	)
	_, foreign := call.open(t, other)
	foreign(input, 404)
	execute(strings.Replace(input, `"orders"`, `"other"`, 1), 404)
	execute(strings.Replace(input, "{", `{"version":null,`, 1), 400)
	execute(strings.Replace(input, "{", `{"dataset_params":{},`, 1), 400)

	rec := execute(input, 200)
	require.Contains(t, rec, `"rows":[[9007199254740993],[null]]`)

	execArtifactSQL(
		t,
		f,
		"update reports set everyone_mask=0 where id=$1",
		report,
	)
	execute(input, 404)
	execArtifactSQL(
		t,
		f,
		"update reports set everyone_mask=7 where id=$1",
		report,
	)

	file := filepath.Join(
		f.artifactPath,
		"artifacts",
		run.String(),
		tab.ID.String(),
	)
	require.NoError(t, os.Remove(file))
	require.Contains(
		t,
		execute(input, 410),
		"result_unavailable",
	)
	execArtifactSQL(
		t,
		f,
		"update artifacts set expires_at=now() where id=$1",
		tab.ID,
	)

	expired := execute(input, 410)
	require.Contains(t, expired, "result_expired")
	execArtifactSQL(t, f, "delete from artifacts where id=$1", tab.ID)
	execute(input, 404)
}
