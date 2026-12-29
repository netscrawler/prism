package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardPublications(t *testing.T) {
	t.Parallel()

	const (
		detail = dashboardList + "/{id}"
		first  = `{"name":"Sales","description":"First","definition":{"schema_version":2,"panels":[{"id":"sales"}],"items":[{"panel":"sales"}],
 "variables":[{"id":"city","type":"single","scope":"dashboard","column":"city","options":["London"]}]}}`
		values = `{"values":{}}`
	)

	second := strings.NewReplacer("Sales", "Costs", "First", "Second", "London", "Paris").
		Replace(first)

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	publisherID, publisher := f.account(t, auth.RoleEditor)
	editorID, editor := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)

	created := f.call(t, owner, http.MethodPost, dashboardList, first, "", 201)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	grants := fmt.Sprintf(`{"owner_id":%q,"everyone":"view","users":[
		{"id":%q,"level":"edit"},{"id":%q,"level":"publish"}],"groups":[]}`, ownerID, editorID, publisherID)

	tag = f.call(t, owner, http.MethodPut, url+"/access", grants, tag, 204).
		Header().
		Get(httplib.HeaderETag)

	get := func(token, path string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(t, token, http.MethodGet, path, "", "", status)
	}
	post := func(token, suffix, match string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(t, token, http.MethodPost, url+suffix, "", match, status)
	}

	f.call(t, owner, http.MethodPost, url+"/view", values, "", 404)

	preview := f.call(
		t,
		editor,
		http.MethodPost,
		url+"/preview",
		values,
		"",
		200,
	)
	validateOpenAPIResponse(t, "POST "+detail+"/preview", preview)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		get(editor, url+"/versions", 200).Body.String(),
	)
	post(editor, "/publish", "", 403)
	post(publisher, "/publish", "", 428)

	tag = post(publisher, "/publish", tag, 204).Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, tag)
	f.call(t, viewer, http.MethodPost, url+"/preview", values, "", 403)
	f.call(t, viewer, http.MethodPost, url+"/view", first, "", 400)

	large := `{"values":{"city":"` + strings.Repeat("x", 1024) + `"}}`
	f.call(t, editor, http.MethodPost, url+"/preview", large, "", 413)

	view := f.call(t, viewer, http.MethodPost, url+"/view", values, "", 200)
	validateOpenAPIResponse(t, "POST "+detail+"/view", view)
	require.NotContains(t, view.Body.String(), "definition")

	for _, suffix := range []string{"/versions", "/versions/1", "/compare?from=1&to=2"} {
		require.NotContains(
			t,
			get(viewer, url+suffix, 403).Body.String(),
			"London",
		)
	}

	readerID, reader := f.account(t, auth.RoleEditor)
	f.call(t, reader, http.MethodPost, url+"/preview", values, "", 403)
	get(reader, url+"/versions", 403)

	var previews, denied, leaks int

	err := f.pool.QueryRow(t.Context(), `select
 count(*) filter(where action='dashboard.preview' and result='success' and object_key=$1),
 count(*) filter(where actor_id=$2 and action in ('dashboard.preview','dashboard.versions') and result='denied' and object_key=''),
 count(*) filter(where details::text like '%London%') from audit_events where object_type='dashboard'`, strings.TrimPrefix(url, dashboardList+"/"), readerID).Scan(&previews, &denied, &leaks)
	require.NoError(t, err)
	require.Equal(t, 1, previews)
	require.Equal(t, 2, denied)
	require.Zero(t, leaks)

	get(editor, url+"/versions/2", 404)
	get(editor, url+"/compare?from=1&to=2", 404)
	post(editor, "/versions/1/rollback", "", 403)
	post(viewer, "/duplicate", "", 403)
	post(editor, "/duplicate", "", 428)
	post(publisher, "/versions/2/rollback", tag, 404)

	saved := f.call(t, editor, http.MethodPut, url+"/draft", second, tag, 204)
	post(editor, "/duplicate", tag, 409)
	post(publisher, "/publish", tag, 409)

	tag = saved.Header().Get(httplib.HeaderETag)

	duplicate := post(editor, "/duplicate", tag, 201)
	validateOpenAPIResponse(t, "POST "+detail+"/duplicate", duplicate)

	copyURL := duplicate.Header().Get(httplib.Location)
	require.NotEqual(t, url, copyURL)
	require.NotEmpty(t, duplicate.Header().Get(httplib.HeaderETag))
	require.JSONEq(t, second, get(editor, copyURL+"/draft", 200).Body.String())
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		get(editor, copyURL+"/versions", 200).Body.String(),
	)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"owner_id":%q,"everyone":null,"users":[],"groups":[]}`,
			editorID,
		),
		get(editor, copyURL+"/access", 200).Body.String(),
	)
	get(owner, copyURL, 404)

	tag = post(owner, "/publish", tag, 204).Header().Get(httplib.HeaderETag)

	comparison := get(editor, url+"/compare?from=1&to=2", 200)
	validateOpenAPIResponse(t, "GET "+detail+"/compare", comparison)

	var pair struct {
		From json.RawMessage `json:"from"`
		To   json.RawMessage `json:"to"`
	}

	require.NoError(t, json.Unmarshal(comparison.Body.Bytes(), &pair))
	require.Contains(t, string(pair.From), "London")
	require.Contains(t, string(pair.To), "Paris")

	post(publisher, "/versions/1/rollback", tag, 204)
	post(publisher, "/versions/1/rollback", tag, 409)
	require.JSONEq(t, first, get(editor, url+"/draft", 200).Body.String())
	require.JSONEq(
		t,
		string(pair.From),
		get(editor, url+"/versions/1", 200).Body.String(),
	)
	require.JSONEq(
		t,
		string(pair.To),
		get(editor, url+"/versions/2", 200).Body.String(),
	)

	restored := get(editor, url+"/versions/3", 200)
	validateOpenAPIResponse(t, "GET "+detail+"/versions/{version}", restored)
	require.Contains(t, restored.Body.String(), "London")
	require.NotContains(t, restored.Body.String(), "Paris")

	history := get(editor, url+"/versions", 200)
	validateOpenAPIResponse(t, "GET "+detail+"/versions", history)
	require.NotContains(t, history.Body.String(), "definition")

	var page struct {
		Total int `json:"total"`
		Items []struct {
			Version   int       `json:"version"`
			Author    uuid.UUID `json:"author_id"`
			Published time.Time `json:"published_at"`
			Name      string    `json:"name"`
		} `json:"items"`
	}

	require.NoError(t, json.Unmarshal(history.Body.Bytes(), &page))
	require.Equal(t, 3, page.Total)
	require.Len(t, page.Items, 3)

	authors := []uuid.UUID{publisherID, ownerID, publisherID}
	names := []string{"Sales", "Costs", "Sales"}

	for i, item := range page.Items {
		require.Equal(t, 3-i, item.Version)
		require.False(t, item.Published.IsZero())
		require.Equal(t, authors[i], item.Author)
		require.Equal(t, names[i], item.Name)
	}
}

func TestPostgresDashboardPublicationRace(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	_, admin := f.account(t, auth.RoleAdmin)
	created := f.call(
		t,
		owner,
		http.MethodPost,
		dashboardList,
		blankDashboard,
		"",
		201,
	)
	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	next := strings.Replace(blankDashboard, "Sales", "Costs", 1)
	start := make(chan struct{})
	done := make(chan int, 2)
	write := func(token, method, suffix, body string) {
		req := httptest.NewRequestWithContext(
			t.Context(),
			method,
			url+suffix,
			strings.NewReader(body),
		)
		req.Header.Set(httplib.Authorization, "Bearer "+token)
		req.Header.Set(httplib.ContentType, "application/json")
		req.Header.Set(httplib.IfMatch, tag)

		rec := httptest.NewRecorder()

		<-start
		f.mux.ServeHTTP(rec, req)

		done <- rec.Code
	}

	go write(owner, http.MethodPut, "/draft", next)
	go write(admin, http.MethodPost, "/publish", "")

	close(start)
	require.ElementsMatch(t, []int{204, 409}, []int{<-done, <-done})

	draft := f.call(t, owner, http.MethodGet, url+"/draft", "", "", 200)
	history := f.call(t, owner, http.MethodGet, url+"/versions", "", "", 200)

	var page struct {
		Total int `json:"total"`
	}

	require.NoError(t, json.Unmarshal(history.Body.Bytes(), &page))

	if page.Total == 0 {
		require.JSONEq(t, next, draft.Body.String())
	} else {
		require.Equal(t, 1, page.Total)
		require.JSONEq(t, blankDashboard, draft.Body.String())
		require.Contains(t, history.Body.String(), "Sales")
	}
}

func TestPostgresDashboardDuplicateSources(t *testing.T) {
	t.Parallel()

	const body = `{"name":"Sales","definition":{"schema_version":2,"nodes":[` + datasetSource + `],"panels":[]}}`

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	_, editor := f.account(t, auth.RoleEditor)
	conn := f.datasetConnection(t, ownerID)
	rec := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
	url := rec.Header().Get(httplib.Location)
	tag := rec.Header().Get(httplib.HeaderETag)
	grants := fmt.Sprintf(
		`{"owner_id":%q,"everyone":"edit","users":[],"groups":[]}`,
		ownerID,
	)

	rec = f.call(t, owner, http.MethodPut, url+"/access", grants, tag, 204)
	tag = rec.Header().Get(httplib.HeaderETag)

	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/connections/"+conn,
		"",
		httplib.ETag("connection", conn, 1),
		204,
	)
	f.call(t, editor, http.MethodPost, url+"/duplicate", "", tag, 422)

	copyRec := f.call(t, owner, http.MethodPost, url+"/duplicate", "", tag, 201)
	copyURL := copyRec.Header().Get(httplib.Location)
	f.call(t, owner, http.MethodGet, copyURL+dashboardCheck, "", "", 403)
	f.call(t, owner, http.MethodGet, url+dashboardCheck, "", "", 204)
}
