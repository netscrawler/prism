package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	datasetSource  = `{"id":"orders","component":"src.postgres","connection":"pg","properties":{"query":"select 1 as id /* SECRET */"}}`
	initialDataset = `{"name":"Sales","description":"v1","definition":{"schema_version":2,"nodes":[` + datasetSource + `],"outputs":[{"node":"orders","table":"orders","columns":[{"name":"id","type":"integer"}]}],"x-ui":{"key":"SECRET"}}}`
	firstVersion   = `{"version":1}`
)

func (f scriptHTTPFixture) datasetConnection(
	t *testing.T,
	owner uuid.UUID,
) string {
	t.Helper()

	id := uuid.NewString()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into connections(id,name,kind,properties,updated_by_id,updated_by_login,revision)
 values($1,'pg','postgres','{}',$2,'owner',1)`,
		id,
		owner,
	)
	require.NoError(t, err)

	return id
}

func (f scriptHTTPFixture) createDataset(
	t *testing.T,
	owner, body string,
) (string, string) {
	t.Helper()

	rec := f.call(t, owner, http.MethodPost, datasetPath, body, "", 201)

	var created struct {
		ID uuid.UUID `json:"id"`
	}

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.NotEqual(t, uuid.Nil, created.ID)

	tag := rec.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, tag)

	return datasetPath + "/" + created.ID.String(), tag
}

func (f scriptHTTPFixture) publishedDataset(
	t *testing.T,
	owner, conn string,
) (string, string) {
	t.Helper()

	path, tag := f.createDataset(t, owner, initialDataset)
	approval := httplib.ETag("connection", conn, 1)
	f.call(
		t,
		owner,
		http.MethodPut,
		path+"/connections/"+conn,
		"",
		approval,
		204,
	)

	rec := f.call(t, owner, http.MethodPost, path+"/publish", "", tag, 200)

	return path, rec.Header().Get(httplib.HeaderETag)
}

func TestPostgresDatasetPublication(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	path, tag := f.createDataset(t, owner, initialDataset)
	call := func(method, suffix, body, etag string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(t, owner, method, path+suffix, body, etag, status)
	}
	draft := func(expected, etag string) {
		t.Helper()

		rec := call(http.MethodGet, "/draft", "", "", 200)
		require.JSONEq(t, expected, rec.Body.String())
		require.Equal(t, etag, rec.Header().Get(httplib.HeaderETag))
	}
	draft(initialDataset, tag)
	require.Equal(
		t,
		tag,
		call(http.MethodGet, "", "", "", 200).Header().Get(httplib.HeaderETag),
	)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		call(http.MethodGet, "/versions", "", "", 200).Body.String(),
	)
	call(http.MethodPost, "/publish", "", "", 428)
	call(http.MethodPost, "/publish", "{}", tag, 400)
	call(http.MethodPost, "/rollback", `{"version":0}`, tag, 400)
	call(http.MethodGet, "/versions/0", "", "", 400)
	call(http.MethodGet, "/versions/1", "", "", 404)
	call(http.MethodPost, "/publish", "", tag, 422)
	call(
		http.MethodPut,
		"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	published := call(http.MethodPost, "/publish", "", tag, 200)
	require.JSONEq(t, firstVersion, published.Body.String())
	call(http.MethodPost, "/publish", "", tag, 409)
	call(http.MethodPut, "/draft", initialDataset, tag, 409)

	tag = published.Header().Get(httplib.HeaderETag)
	call(http.MethodPut, "/draft", "{}", tag, 422)

	changed := strings.Replace(initialDataset, "v1", "v2", 1)
	updated := call(
		http.MethodPut,
		"/draft",
		changed,
		tag,
		204,
	).Header().
		Get(httplib.HeaderETag)
	call(http.MethodPost, "/rollback", firstVersion, tag, 409)
	draft(changed, updated)

	second := call(http.MethodPost, "/publish", "", updated, 200)
	require.JSONEq(t, `{"version":2}`, second.Body.String())

	tag = second.Header().Get(httplib.HeaderETag)

	broken := strings.Replace(changed, "integer", "string", 1)

	tag = call(
		http.MethodPut,
		"/draft",
		broken,
		tag,
		204,
	).Header().
		Get(httplib.HeaderETag)
	call(http.MethodPost, "/publish", "", tag, 422)
	call(http.MethodPost, "/rollback", `{"version":99}`, tag, 404)
	call(http.MethodDelete, "/connections/"+conn, "", "", 204)
	call(http.MethodPost, "/rollback", firstVersion, tag, 422)
	draft(broken, tag)
	call(
		http.MethodPut,
		"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)

	rollback := call(http.MethodPost, "/rollback", firstVersion, tag, 200)
	require.JSONEq(t, `{"version":3}`, rollback.Body.String())
	draft(initialDataset, rollback.Header().Get(httplib.HeaderETag))

	history := call(http.MethodGet, "/versions?limit=1&offset=1", "", "", 200)

	var page httplib.List[struct {
		Version int `json:"version"`
	}]

	require.NoError(t, json.Unmarshal(history.Body.Bytes(), &page))
	require.Equal(t, 3, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, 2, page.Items[0].Version)

	for i, desc := range []string{"v1", "v2", "v1"} {
		body := call(
			http.MethodGet,
			fmt.Sprintf("/versions/%d", i+1),
			"",
			"",
			200,
		).Body.String()
		require.Contains(t, body, desc)
		require.Contains(t, body, "integer")
		require.NotContains(t, body, "SECRET")
	}

	var events int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), `select count(*) from audit_events where object_type='dataset'
 and result='success' and action<>'dataset.connection' and details::text not like '%SECRET%'`).
			Scan(&events),
	)
	require.Equal(t, 6, events)
}

func TestPostgresDatasetPublicationAccess(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	_, other := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	f.call(t, viewer, http.MethodPost, datasetPath, initialDataset, "", 403)
	f.call(t, other, http.MethodPost, datasetPath, initialDataset, "", 422)

	path, tag := f.publishedDataset(t, owner, conn)

	for _, op := range []struct{ method, suffix, body string }{
		{http.MethodGet, "/draft", ""},
		{http.MethodGet, "/versions", ""},
		{http.MethodGet, "/versions/1", ""},
		{http.MethodPut, "/draft", initialDataset},
		{http.MethodPost, "/publish", ""},
		{http.MethodPost, "/rollback", firstVersion},
	} {
		f.call(t, other, op.method, path+op.suffix, op.body, "", 404)
	}

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,level) select id,'use' from datasets`,
	)
	require.NoError(t, err)

	for _, suffix := range []string{"/versions", "/versions/1"} {
		f.call(t, other, http.MethodGet, path+suffix, "", "", 403)
	}

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='view'`)
	require.NoError(t, err)

	for _, suffix := range []string{"/versions", "/versions/1"} {
		rec := f.call(t, viewer, http.MethodGet, path+suffix, "", "", 200)
		require.NotContains(t, rec.Body.String(), "SECRET")
	}

	f.call(t, other, http.MethodGet, path+"/draft", "", "", 403)
	f.call(t, other, http.MethodPut, path+"/draft", initialDataset, tag, 403)
	f.call(t, other, http.MethodPost, path+"/publish", "", tag, 403)
	f.call(t, other, http.MethodPost, path+"/rollback", firstVersion, tag, 403)

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='edit'`)
	require.NoError(t, err)
	f.call(t, other, http.MethodGet, path+"/draft", "", "", 422)
	f.call(t, other, http.MethodPut, path+"/draft", initialDataset, tag, 422)

	_, err = f.pool.Exec(
		t.Context(),
		`update source_access set everyone_mask=2`,
	)
	require.NoError(t, err)
	f.call(t, other, http.MethodGet, path+"/draft", "", "", 200)
	f.call(t, other, http.MethodPut, path+"/draft", initialDataset, tag, 204)
}

func (f scriptHTTPFixture) concurrentDatasetPosts(
	t *testing.T,
	first, firstTag, firstToken, second, secondTag, secondToken string,
) []int {
	t.Helper()

	start := make(chan struct{})
	results := make(chan int, 2)
	post := func(path, tag, token string) {
		req := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodPost,
			path,
			nil,
		)
		req.Header.Set(httplib.Authorization, "Bearer "+token)
		req.Header.Set(httplib.IfMatch, tag)

		rec := httptest.NewRecorder()

		<-start
		f.mux.ServeHTTP(rec, req)

		results <- rec.Code
	}

	go post(first, firstTag, firstToken)
	go post(second, secondTag, secondToken)

	close(start)

	return []int{<-results, <-results}
}

func TestPostgresDatasetConcurrentPublication(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, admin := f.account(t, auth.RoleAdmin)
	conn := f.datasetConnection(t, ownerID)
	a, ta := f.publishedDataset(t, owner, conn)
	b, tb := f.publishedDataset(t, owner, conn)
	link := func(path, tag, source string) string {
		t.Helper()

		node := fmt.Sprintf(
			`{"id":"orders","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}}`,
			strings.TrimPrefix(source, datasetPath+"/"),
		)
		body := strings.Replace(initialDataset, datasetSource, node, 1)

		return f.call(t, owner, http.MethodPut, path+"/draft", body, tag, 204).
			Header().
			Get(httplib.HeaderETag)
	}

	ta = link(a, ta, b)
	tb = link(b, tb, a)

	codes := f.concurrentDatasetPosts(
		t,
		a+"/publish",
		ta,
		owner,
		b+"/publish",
		tb,
		admin,
	)
	require.ElementsMatch(t, []int{200, 422}, codes)

	var versions int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), "select count(*) from dataset_versions").
			Scan(&versions),
	)
	require.Equal(t, 3, versions)
}

func TestPostgresDatasetPinnedSources(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	otherID, other := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	path, _ := f.publishedDataset(t, owner, conn)

	id := strings.TrimPrefix(path, datasetPath+"/")
	nodes := fmt.Sprintf(
		`{"id":"orders","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders","version":1}},
 {"id":"current","component":"src.dataset","properties":{"dataset_id":%[1]q,"table":"orders"}}`,
		id,
	)
	body := strings.Replace(initialDataset, datasetSource, nodes, 1)
	f.call(t, other, http.MethodPost, datasetPath, body, "", 422)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,account_id,level) values($1,$2,'use')`,
		id,
		otherID,
	)
	require.NoError(t, err)

	child, tag := f.createDataset(t, other, body)
	publish := child + "/publish"
	rec := f.call(t, other, http.MethodPost, publish, "", tag, 200)

	_, err = f.pool.Exec(
		t.Context(),
		`delete from dataset_grants where dataset_id=$1`,
		id,
	)
	require.NoError(t, err)
	f.call(
		t,
		other,
		http.MethodPost,
		publish,
		"",
		rec.Header().Get(httplib.HeaderETag),
		422,
	)
}

func TestPostgresDatasetPublishedWarning(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	source, _ := f.publishedDataset(t, owner, conn)
	path, tag := f.publishedDataset(t, owner, conn)
	node := fmt.Sprintf(
		`{"id":"orders","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}}`,
		strings.TrimPrefix(source, datasetPath+"/"),
	)
	body := strings.Replace(initialDataset, datasetSource, node, 1)
	rec := f.call(t, owner, http.MethodPut, path+"/draft", body, tag, 204)
	f.call(t, owner, http.MethodDelete, path+"/connections/"+conn, "", "", 204)

	for _, url := range []string{datasetPath, path} {
		response := f.call(t, owner, http.MethodGet, url, "", "", 200)
		require.Contains(t, response.Body.String(), `"connection_warning":true`)
	}

	f.call(
		t,
		owner,
		http.MethodPost,
		path+"/publish",
		"",
		rec.Header().Get(httplib.HeaderETag),
		200,
	)

	current := f.call(t, owner, http.MethodGet, path, "", "", 200)
	require.NotContains(t, current.Body.String(), "connection_warning")
}

func TestPostgresDatasetRefresh(t *testing.T) {
	t.Parallel()

	const body = `{"name":"Sales","definition":{"schema_version":2,
		"materialization":{"combinations":[{}]},"nodes":[` + datasetSource + `],
		"outputs":[{"node":"orders","table":"orders","columns":[{"name":"value","type":"string"}]}]}}`

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, editor := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	path, tag := f.createDataset(t, owner, body)
	checkModes := func(token string, draft, published bool) {
		t.Helper()

		rec := f.call(t, token, http.MethodGet, path, "", "", 200)
		validateOpenAPIResponse(t, "GET "+datasetPath+"/{id}", rec)
		require.NotContains(t, rec.Body.String(), "combinations")
		require.NotContains(t, rec.Body.String(), "SECRET")

		var item map[string]any

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &item))
		require.Equal(t, draft, item["draft_materialized"] == true)
		require.Equal(t, published, item["published_materialized"] == true)
	}
	checkModes(owner, true, false)
	f.call(t, owner, http.MethodPut, path+"/connections/"+conn, "",
		httplib.ETag("connection", conn, 1), 204)

	published := f.call(
		t,
		owner,
		http.MethodPost,
		path+"/publish",
		"",
		tag,
		200,
	)

	refresh := func(token, input string, status int) {
		t.Helper()

		rec := f.call(
			t,
			token,
			http.MethodPost,
			path+"/refresh",
			input,
			"",
			status,
		)
		if status == http.StatusNoContent {
			require.Empty(t, rec.Body.String())
		} else {
			validateOpenAPIResponse(
				t,
				"POST /api/v1/datasets/{id}/refresh",
				rec,
			)
			require.NotContains(t, rec.Body.String(), "SECRET")
		}
	}
	refresh(owner, "{}", 400)
	refresh(editor, "", 404)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,level) select id,'use' from datasets`,
	)
	require.NoError(t, err)
	checkModes(editor, false, false)
	refresh(editor, "", 403)

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='view'`)
	require.NoError(t, err)
	checkModes(editor, true, false)
	refresh(editor, "", 403)
	f.call(
		t,
		owner,
		http.MethodPost,
		path+"/query",
		`{"table":"orders"}`,
		"",
		404,
	)

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='edit'`)
	require.NoError(t, err)
	checkModes(editor, true, true)
	refresh(editor, "", 204)

	rec := f.call(
		t,
		owner,
		http.MethodPost,
		path+"/query",
		`{"table":"orders"}`,
		"",
		200,
	)
	require.JSONEq(
		t,
		`{"version":1,"table":"orders","columns":[{"name":"value","type":"string"}],
		"rows":[["source-row"],["second"],["third"]]}`,
		rec.Body.String(),
	)

	live := strings.Replace(
		body,
		`"materialization":{"combinations":[{}]},`,
		"",
		1,
	)

	tag = published.Header().Get(httplib.HeaderETag)

	saved := f.call(t, owner, http.MethodPut, path+"/draft", live, tag, 204)
	checkModes(owner, false, true)

	tag = saved.Header().Get(httplib.HeaderETag)

	second := f.call(t, owner, http.MethodPost, path+"/publish", "", tag, 200)
	f.call(
		t,
		owner,
		http.MethodPut,
		path+"/draft",
		body,
		second.Header().Get(httplib.HeaderETag),
		204,
	)
	checkModes(owner, true, false)
}

func TestPostgresDatasetResultHistory(t *testing.T) {
	t.Parallel()

	const (
		body = `{"name":"Sales","definition":{"schema_version":2,
			"retention":{"max_versions":2},"materialization":{"combinations":[{}]},
			"nodes":[` + datasetSource + `],
			"outputs":[{"node":"orders","table":"orders","columns":[{"name":"value","type":"string"}]}]}}`
		input     = `{"table":"orders","version":1}`
		operation = "POST /api/v1/datasets/{id}/results"
	)

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, editor := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	path, tag := f.createDataset(t, owner, body)
	f.call(t, owner, http.MethodPut, path+"/connections/"+conn, "",
		httplib.ETag("connection", conn, 1), 204)
	f.call(t, owner, http.MethodPost, path+"/publish", "", tag, 200)

	history := func(status int) *httptest.ResponseRecorder {
		t.Helper()

		rec := f.call(
			t,
			editor,
			http.MethodPost,
			path+"/results",
			input,
			"",
			status,
		)
		validateOpenAPIResponse(t, operation, rec)

		return rec
	}
	restore := func(id int64, status int) {
		t.Helper()

		target := fmt.Sprintf("%s/results/%d/restore", path, id)
		rec := f.call(t, editor, http.MethodPost, target, input, "", status)

		if status == http.StatusNoContent {
			require.Empty(t, rec.Body.String())
		} else {
			validateOpenAPIResponse(t, operation+"/{result_id}/restore", rec)
		}
	}

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,level) select id,'use' from datasets`,
	)
	require.NoError(t, err)
	history(403)

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='view'`)
	require.NoError(t, err)
	require.JSONEq(t, `{"items":[]}`, history(200).Body.String())

	f.call(t, owner, http.MethodPost, path+"/refresh", "", "", 204)

	var result struct {
		Items []struct {
			ID      int64 `json:"id"`
			Current bool  `json:"current"`
		} `json:"items"`
	}

	read := func() {
		t.Helper()
		require.NoError(t, json.Unmarshal(history(200).Body.Bytes(), &result))
	}
	read()
	require.Len(t, result.Items, 1)

	first := result.Items[0].ID
	restore(first, 403)

	_, err = f.pool.Exec(t.Context(), `update dataset_grants set level='edit'`)
	require.NoError(t, err)
	restore(first+1, 404)
	f.call(t, owner, http.MethodPost, path+"/refresh", "", "", 204)
	restore(first, 204)
	restore(first, 404)
	read()
	require.Len(t, result.Items, 2)
	require.True(t, result.Items[0].Current)
	require.False(t, result.Items[1].Current)
	require.Greater(t, result.Items[0].ID, result.Items[1].ID)
}

func TestPostgresDatasetQuery(t *testing.T) {
	t.Parallel()

	const (
		operation = "POST /api/v1/datasets/{id}/query"
		input     = `{"table":"sales"}`
		body      = `{"name":"Sales","definition":{"schema_version":2,
		"cache":{"ttl_seconds":60,"on_error":"last_success","max_age_seconds":3600},
		"nodes":[` + datasetSource + `,
		{"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select value from orders where value = 'second'"}},
		{"id":"empty","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select value from orders where false"}},
		{"id":"invalid","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select 1/0 as value from orders"}}],
		"outputs":[{"node":"sales","table":"sales","columns":[{"name":"value","type":"string"}]},
		{"node":"empty","table":"empty","columns":[{"name":"value","type":"string"}]},
		{"node":"invalid","table":"invalid","columns":[{"name":"value","type":"number"}]}]}}`
	)

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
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

	query := func(body string, status int) *httptest.ResponseRecorder {
		t.Helper()

		rec := f.call(
			t,
			viewer,
			http.MethodPost,
			path+"/query",
			body,
			"",
			status,
		)
		validateOpenAPIResponse(t, operation, rec)
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
		require.NotContains(t, rec.Body.String(), "SECRET")

		return rec
	}
	query(input, 404)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,level) select id,'use' from datasets`,
	)
	require.NoError(t, err)

	query(`{"table":"sales","version":0}`, 400)
	query(`{"table":"sales","version":2147483648}`, 400)
	query(`{"table":"sales","version":2147483647}`, 404)
	query(`{"table":"orders"}`, 422)
	query(`{"table":"sales","params":{"unknown":"SECRET"}}`, 422)

	query(`{"table":"invalid"}`, 500)

	empty := query(`{"table":"empty"}`, 200)
	require.Contains(t, empty.Body.String(), `"rows":[]`)

	for _, request := range []string{input, `{"table":"sales","version":1}`} {
		rec := query(request, 200)
		require.JSONEq(
			t,
			`{"version":1,"table":"sales","columns":[{"name":"value","type":"string"}],"rows":[["second"]]}`,
			rec.Body.String(),
		)
	}

	// Отказ записи нового результата не затрагивает сохранённые строки.
	_, err = f.pool.Exec(t.Context(), `
		update dataset_results set created_at = now() - interval '2 minutes';
		alter table dataset_results add constraint "SECRET" check (false) not valid`)
	require.NoError(t, err)

	var stale struct {
		Warning string     `json:"warning"`
		Rows    [][]string `json:"rows"`
	}

	require.NoError(t, json.Unmarshal(query(input, 200).Body.Bytes(), &stale))
	require.NotEmpty(t, stale.Warning)
	require.Equal(t, [][]string{{"second"}}, stale.Rows)

	_, err = f.pool.Exec(t.Context(), "delete from dataset_grants")
	require.NoError(t, err)
	query(input, 404)
}

func TestPostgresDatasetSource(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	path, tag := f.publishedDataset(t, owner, f.datasetConnection(t, ownerID))
	draft, _ := f.createDataset(
		t,
		owner,
		strings.Replace(initialDataset, "Sales", "Draft", 1),
	)
	f.call(t, owner, http.MethodGet, draft+"/source", "", "", 404)

	get := func(query string, status int) string {
		t.Helper()

		rec := f.call(
			t,
			viewer,
			http.MethodGet,
			path+"/source"+query,
			"",
			"",
			status,
		)
		if status == 200 {
			validateOpenAPIResponse(t, "GET "+datasetPath+"/{id}/source", rec)
		}

		return rec.Body.String()
	}
	get("", 404)

	changed := strings.Replace(
		initialDataset,
		`"nodes":`,
		`"parameters":[{"name":"region","type":"string","required":true,"default":"SECRET"},{"name":"count","type":"integer"}],"nodes":`,
		1,
	)

	tag = f.call(t, owner, http.MethodPut, path+"/draft", changed, tag, 204).
		Header().
		Get(httplib.HeaderETag)
	tag = f.call(t, owner, http.MethodPost, path+"/publish", "", tag, 200).
		Header().
		Get(httplib.HeaderETag)
	f.call(t, owner, http.MethodPut, path+"/draft", initialDataset, tag, 204)

	_, err := f.pool.Exec(
		t.Context(),
		`insert into dataset_grants(dataset_id,level) select id,'use' from datasets`,
	)
	require.NoError(t, err)

	catalog := f.call(t, viewer, http.MethodGet, datasetPath, "", "", 200)
	validateOpenAPIResponse(t, "GET "+datasetPath, catalog)
	require.Contains(t, catalog.Body.String(), `"published":true`)
	require.JSONEq(t, `{"version":2,"tables":["orders"],"parameters":[
        {"name":"region","type":"string","required":true,"has_default":true},
        {"name":"count","type":"integer","required":false,"has_default":false}
    ]}`, get("", 200))
	require.JSONEq(
		t,
		`{"version":1,"tables":["orders"],"parameters":[]}`,
		get("?version=1", 200),
	)
	get("?version=3", 404)

	for _, query := range []string{"?version=0", "?version=-1", "?version=bad", "?version=1&version=2", "?version=", "?version=2147483648", "?other=1"} {
		get(query, 400)
	}

	_, err = f.pool.Exec(t.Context(), `delete from dataset_grants`)
	require.NoError(t, err)
	get("?version=1", 404)
}
