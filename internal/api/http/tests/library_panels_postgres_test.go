package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

func TestPostgresLibraryPanelHTTP(t *testing.T) {
	t.Parallel()

	const (
		list   = "/api/v1/library-panels"
		detail = list + "/{id}"
		first  = `{"name":"Sales","panel":{"title":"First"}}`
		next   = `{"name":"Sales","panel":{"title":"Next"}}`
	)

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	editorID, editor := f.account(t, auth.RoleEditor)
	_, viewer := f.account(t, auth.RoleViewer)
	_, reader := f.account(t, auth.RoleEditor)
	get := func(token, url string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(t, token, http.MethodGet, url, "", "", status)
	}
	get("", list, 401)
	get(viewer, list, 403)
	get(owner, list+"?limit=-1", 400)
	f.call(
		t,
		owner,
		http.MethodPost,
		list,
		`{"name":"x","panel":{"id":"local"}}`,
		"",
		422,
	)

	created := f.call(t, owner, http.MethodPost, list, first, "", 201)
	validateOpenAPIResponse(t, "POST "+list, created)

	url := created.Header().Get(httplib.Location)
	tag := created.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, tag)
	get(editor, url, 404)
	get(editor, url+"/versions", 404)
	f.call(t, editor, http.MethodPut, url, next, "", 404)
	require.JSONEq(
		t,
		`{"total":0,"items":[]}`,
		get(reader, list, 200).Body.String(),
	)

	access := url + "/access"
	grants := fmt.Sprintf(
		`{"owner_id":%q,"everyone":"view","users":[{"id":%q,"level":"edit"}],"groups":[]}`,
		ownerID,
		editorID,
	)
	f.call(t, owner, http.MethodPut, access, grants, "", 428)

	updated := f.call(t, owner, http.MethodPut, access, grants, tag, 204)
	rights := get(owner, access, 200)
	validateOpenAPIResponse(t, "GET "+detail+"/access", rights)
	require.JSONEq(t, grants, rights.Body.String())
	require.Equal(
		t,
		updated.Header().Get(httplib.HeaderETag),
		rights.Header().Get(httplib.HeaderETag),
	)
	get(editor, access, 403)
	f.call(t, editor, http.MethodPut, access, grants, "", 403)
	f.call(t, reader, http.MethodPut, url, next, tag, 403)
	f.call(t, editor, http.MethodPut, url, next, tag, 409)
	f.call(t, editor, http.MethodPut, url, next, "", 428)
	get(viewer, url, 403)

	catalog := get(reader, list+"?limit=1&offset=0", 200)
	validateOpenAPIResponse(t, "GET "+list, catalog)
	require.NotContains(t, catalog.Body.String(), "First")

	item := get(reader, url, 200)
	validateOpenAPIResponse(t, "GET "+detail, item)
	require.Contains(t, item.Body.String(), "First")

	tag = updated.Header().Get(httplib.HeaderETag)
	require.Equal(t, tag, item.Header().Get(httplib.HeaderETag))

	saved := f.call(t, editor, http.MethodPut, url, next, tag, 204)
	conflict := f.call(t, owner, http.MethodPut, url, first, tag, 409)
	require.Equal(
		t,
		saved.Header().Get(httplib.HeaderETag),
		conflict.Header().Get(httplib.HeaderETag),
	)

	history := get(reader, url+"/versions?limit=1", 200)
	validateOpenAPIResponse(t, "GET "+detail+"/versions", history)
	require.Contains(t, history.Body.String(), `"total":2`)
	require.Contains(t, history.Body.String(), "Next")
	require.NotContains(t, history.Body.String(), "First")
}

func TestPostgresLibraryPanelBusy(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	_, owner := f.account(t, auth.RoleEditor)
	created := f.call(
		t,
		owner,
		http.MethodPost,
		"/api/v1/library-panels",
		`{"name":"Sales","panel":{"title":"First"}}`,
		"",
		201,
	)
	id := path.Base(created.Header().Get(httplib.Location))
	ctx := t.Context()
	tx, err := f.pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(
		ctx,
		"select id from library_panels where id=$1 for update",
		id,
	)
	require.NoError(t, err)

	body := fmt.Sprintf(
		`{"name":"Sales","definition":{"schema_version":2,"panels":[{"id":"sales","title":"First","library":{"id":%q,"version":1}}],"items":[{"panel":"sales"}]}}`,
		id,
	)
	conflict := f.call(t, owner, http.MethodPost, dashboardList, body, "", 409)
	require.Empty(t, conflict.Header().Get(httplib.HeaderETag))
	require.Contains(t, conflict.Body.String(), "version_conflict")
	require.NotContains(t, conflict.Body.String(), "etag")
}
