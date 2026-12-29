package tests

import (
	"fmt"
	"net/http"
	"path"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardLibraryLinks(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	editorID, editor := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)

	const template = `{"name":"Sales","panel":{"title":"First"}}`

	created := f.call(
		t,
		owner,
		http.MethodPost,
		"/api/v1/library-panels",
		template,
		"",
		201,
	)
	library := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	link := fmt.Sprintf(`,"library":{"id":%q,"version":1}`, path.Base(library))
	dashboard := func(first, second string) string {
		return `{"name":"Public","definition":{"schema_version":2,"panels":[
 {"id":"a","title":"First","layout":{"x":2,"y":0,"w":3,"h":4}` + first + `},
 {"id":"b","title":"First"` + second + `},{"id":"copy","title":"First"}],
 "items":[{"panel":"a"},{"group":{"id":"g","panels":["b","copy"]}}]}}`
	}
	full := dashboard(link, link)
	hidden := f.call(t, editor, http.MethodPost, dashboardList, full, "", 422)
	require.Contains(t, hidden.Body.String(), "invalid_library_panel")
	require.NotContains(t, hidden.Body.String(), path.Base(library))
	f.call(
		t,
		owner,
		http.MethodPost,
		dashboardList,
		strings.Replace(full, "First", "Forged", 1),
		"",
		422,
	)

	grants := fmt.Sprintf(
		`{"owner_id":%q,"everyone":null,"users":[{"id":%q,"level":"edit"}],"groups":[]}`,
		ownerID,
		editorID,
	)

	tag = f.call(t, owner, http.MethodPut, library+"/access", grants, tag, 204).
		Header().
		Get(httplib.HeaderETag)

	create := func(body string, publish bool) (string, string) {
		t.Helper()

		res := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
		url := res.Header().Get(httplib.Location)
		etag := res.Header().Get(httplib.HeaderETag)

		if publish {
			access := strings.Replace(
				grants,
				`"everyone":null`,
				`"everyone":"view"`,
				1,
			)

			etag = f.call(t, owner, http.MethodPut, url+"/access", access, etag, 204).
				Header().
				Get(httplib.HeaderETag)
			etag = f.call(t, owner, http.MethodPost, url+"/publish", "", etag, 204).
				Header().
				Get(httplib.HeaderETag)
		}

		return url, etag
	}
	url, etag := create(full, true)
	draft := strings.Replace(dashboard(link, ""), "Public", "Private", 1)

	etag = f.call(t, owner, http.MethodPut, url+"/draft", draft, etag, 204).
		Header().
		Get(httplib.HeaderETag)

	onlyDraft, _ := create(full, false)
	onlyPublished, rev := create(full, true)
	f.call(
		t,
		owner,
		http.MethodPut,
		onlyPublished+"/draft",
		dashboard("", ""),
		rev,
		204,
	)

	update := strings.Replace(template, "First", "Second", 1)
	get := func(route string) string {
		t.Helper()

		return f.call(
			t,
			owner,
			http.MethodGet,
			route,
			"",
			"",
			200,
		).Body.String()
	}

	f.call(t, editor, http.MethodPut, library, update, tag, 403)
	require.NotContains(t, get(onlyDraft+"/draft"), "Second")
	require.NotContains(t, get(url+"/draft"), "Second")
	require.Contains(t, get(url+"/versions"), `"total":1`)

	oversized := strings.Replace(update, "Second", strings.Repeat("x", 550), 1)
	f.call(t, owner, http.MethodPut, library, oversized, tag, 422)
	f.call(t, owner, http.MethodPut, library, update, tag, 204)
	f.call(t, owner, http.MethodPost, dashboardList, full, "", 422)
	f.call(t, owner, http.MethodPut, url+"/draft", draft, etag, 409)
	require.Contains(t, get(url+"/draft"), "Private")
	require.Equal(t, 1, strings.Count(get(url+"/draft"), "Second"))
	require.Equal(t, 2, strings.Count(get(onlyDraft+"/draft"), "Second"))
	require.NotContains(t, get(onlyPublished+"/draft"), "Second")
	require.Contains(t, get(onlyDraft+"/versions"), `"total":0`)

	for _, published := range []string{url, onlyPublished} {
		require.NotContains(t, get(published+"/versions/1"), "Second")
		require.Equal(
			t,
			2,
			strings.Count(get(published+"/versions/2"), "Second"),
		)

		view := f.call(
			t,
			viewer,
			http.MethodPost,
			published+"/view",
			"{}",
			"",
			200,
		)
		require.Contains(t, view.Body.String(), `"name":"Public"`)
		require.Contains(t, view.Body.String(), `"titles":`)

		for _, value := range []string{`"a":"Second"`, `"b":"Second"`, `"copy":"First"`, `"x":2`, `"version":2`} {
			require.Contains(t, view.Body.String(), value)
		}

		require.NotContains(t, view.Body.String(), "library")
	}

	current := f.call(t, owner, http.MethodGet, url+"/draft", "", "", 200).
		Header().
		Get(httplib.HeaderETag)
	f.call(t, owner, http.MethodPut, url+"/draft", full, current, 422)

	restored := f.call(
		t,
		owner,
		http.MethodPost,
		url+"/versions/1/rollback",
		"",
		current,
		204,
	)
	require.NotContains(t, get(url+"/versions/3"), "Second")

	duplicate := f.call(
		t,
		owner,
		http.MethodPost,
		url+"/duplicate",
		"",
		restored.Header().Get(httplib.HeaderETag),
		201,
	)
	require.JSONEq(
		t,
		get(url+"/draft"),
		get(duplicate.Header().Get(httplib.Location)+"/draft"),
	)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/draft",
		draft,
		restored.Header().Get(httplib.HeaderETag),
		204,
	)
}

func TestPostgresDashboardLibrarySource(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	ds, dsTag := f.publishedDataset(t, owner, f.datasetConnection(t, ownerID))
	created := f.call(
		t,
		owner,
		http.MethodPost,
		"/api/v1/library-panels",
		`{"name":"Sales","panel":{"title":"First"}}`,
		"",
		201,
	)
	library := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	body := fmt.Sprintf(
		`{"name":"Orders","definition":{"schema_version":2,"panels":[{"id":"a","title":"First","library":{"id":%q,"version":1}}],"items":[{"panel":"a"}]}}`,
		path.Base(library),
	)
	res := f.call(t, owner, http.MethodPost, dashboardList, body, "", 201)
	url := res.Header().Get(httplib.Location)
	f.call(
		t,
		owner,
		http.MethodPost,
		url+"/publish",
		"",
		res.Header().Get(httplib.HeaderETag),
		204,
	)

	update := fmt.Sprintf(
		`{"name":"Sales","panel":{"nodes":[{"id":"orders","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}}],"source":{"scope":"local","node":"orders","table":"orders"}}}`,
		path.Base(ds),
	)
	f.call(t, owner, http.MethodPut, library, update, tag, 204)
	f.call(t, owner, http.MethodPost, url+"/view", "{}", "", 403)
	f.call(t, owner, http.MethodPost, ds+"/archive", "", dsTag, 409)
	f.call(
		t,
		owner,
		http.MethodPut,
		url+"/datasets/"+path.Base(ds),
		"",
		dsTag,
		204,
	)
	require.Contains(
		t,
		f.call(
			t,
			owner,
			http.MethodGet,
			url+"/versions/2",
			"",
			"",
			200,
		).Body.String(),
		path.Base(ds),
	)
}
