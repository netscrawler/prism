package tests

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/exploration"
	"prism/internal/testpostgres"

	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationApplication(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	owner, _ := fixture.account(t, auth.RoleAdmin)
	_, token := fixture.account(t, auth.RoleEditor)
	user := authClient{bearer: token}
	jira := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.Header.Get("Authorization") != "Bearer jira-secret" ||
				q.Get("jql") != "project = QA" ||
				q.Get("fields") != "summary" {
				http.Error(w, "jira-secret", http.StatusBadRequest)

				return
			}

			if q.Get("startAt") == "20" {
				_, _ = io.WriteString(w, `{"issues":[]}`)

				return
			}

			_, _ = io.WriteString(
				w,
				`{"issues":[{"key":"QA-1","fields":{"summary":"demo"}},{"key":"QA-2"}]}`,
			)
		}),
	)

	defer jira.Close()

	store := connection.NewStore(sqlcgen.New(pool), explorationTestKey(t))
	_, err := store.Insert(
		ctx,
		connection.Jira,
		"tracker",
		connection.JiraConfig{
			JiraHost:  jira.URL,
			AuthToken: "jira-secret",
			Timeout:   time.Second,
		},
		connection.Actor{ID: pg(owner), Login: "owner"},
	)
	require.NoError(t, err)

	var call explorationCall = newAuthCall(t, pool)

	session, execute := call.open(t, user)

	upload := call(
		authClient{bearer: token, contentType: "application/octet-stream"},
		http.MethodPost,
		session+"/files?format=tsv",
		"issue\tteam\nQA-2\tSales\nQA-1\tSupport\n",
		http.StatusOK,
	)

	var teams exploration.Result

	require.NoError(t, json.Unmarshal(upload.Body.Bytes(), &teams))

	const input = `{"kind":"jira","connection":"tracker","table":"project = QA","params":{"fields":"summary"}}`

	for _, bad := range []string{`"jql":"other"`, `"token":"jira-secret"`, `"fields":null`, `"fields":1`} {
		execute(strings.Replace(input, `"fields":"summary"`, bad, 1), 400)
	}

	execute(strings.Replace(input, "{", `{"sql":"select 1",`, 1), 400)
	execute(input, 404)

	_, err = pool.Exec(
		ctx,
		`update exploration_limits set limits=limits || '{"rows":1}';
 update source_access set everyone_mask=2 where name='tracker'`,
	)
	require.NoError(t, err)
	require.NotContains(
		t,
		execute(strings.Replace(input, "summary", "missing", 1), 503),
		"jira-secret",
	)

	empty := execute(
		strings.Replace(input, `"fields"`, `"startAt":"20","fields"`, 1),
		200,
	)
	require.Contains(t, empty, `"name":"value"`)
	require.Contains(t, empty, `"rows":[]`)
	require.Contains(t, empty, `"completeness":"unknown"`)

	var result exploration.Result

	require.NoError(t, json.Unmarshal([]byte(execute(input, 200)), &result))
	require.Len(t, result.Rows, 1)
	require.Equal(t, "truncated", result.Completeness)
	require.Contains(t, result.Rows[0], "QA-1")

	sql := fmt.Sprintf(
		`{"kind":"duckdb","sql":"select j.key, t.team from %s j join %s t on j.key = t.issue"}`,
		result.Name,
		teams.Name,
	)
	joined := call(user, http.MethodPost, session+"/sql", sql, 200)
	require.NoError(t, json.Unmarshal(joined.Body.Bytes(), &result))
	require.Equal(t, [][]any{{"QA-1", "Support"}}, result.Rows)
	require.Equal(t, "unknown", result.Completeness)

	const history = "/api/v1/exploration-history"

	list := call(user, http.MethodGet, history, "", 200)
	validateOpenAPIResponse(t, "GET "+history, list)
	require.NotContains(t, list.Body.String(), "jira-secret")

	var entries []exploration.Execution

	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &entries))
	require.Len(t, entries, 6)
	require.Equal(t, "project = QA", entries[1].Table)
	require.JSONEq(t, `{"fields":"summary"}`, string(entries[1].Params))

	for _, entry := range entries[:2] {
		require.True(t, entry.Available)
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			200,
		)
	}

	_, err = pool.Exec(
		ctx,
		`update source_access set everyone_mask=0 where name='tracker'`,
	)
	require.NoError(t, err)

	for _, entry := range entries[:2] {
		call(
			user,
			http.MethodGet,
			history+"/"+entry.ID.String()+"/result",
			"",
			404,
		)
	}

	call(user, http.MethodPost, session+"/sql", sql, 404)
	execute(input, 404)
}
