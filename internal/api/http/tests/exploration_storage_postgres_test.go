package tests

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	draftURL        = "/api/v1/exploration-draft"
	explorationsURL = "/api/v1/explorations"
	explorationPath = explorationsURL + "/{exploration_id}"
	workspace       = `{"schema_version":2,"active_tab":"sales","tabs":[{"id":"sales","state":{"width":320}},{"id":"other"}]}`
	namedWorkspace  = `{"name":"Sales","description":"December","notes":"review",` +
		`"schema_version":2,"tabs":[{"id":"sales","sources":[{"kind":"postgres","id":"db","settings":{"connection":"analytics"}}]}]}`
)

func TestPostgresExplorationDraft(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	_, token := fixture.account(t, auth.RoleViewer)
	_, other := fixture.account(t, auth.RoleAdmin)
	user := authClient{bearer: token}
	call := newAuthCall(t, pool)
	call(authClient{}, http.MethodGet, draftURL, "", http.StatusUnauthorized)
	call(
		authClient{},
		http.MethodPut,
		draftURL,
		workspace,
		http.StatusUnauthorized,
	)

	call(
		authClient{},
		http.MethodPost,
		explorationsURL,
		"{",
		http.StatusBadRequest,
	)
	call(
		authClient{},
		http.MethodPut,
		draftURL,
		strings.Repeat("x", 1025),
		http.StatusRequestEntityTooLarge,
	)

	get := call(user, http.MethodGet, draftURL, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+draftURL, get)
	require.JSONEq(t, "null", get.Body.String())
	call(
		user,
		http.MethodPut,
		draftURL,
		workspace,
		http.StatusPreconditionRequired,
	)

	user.etag = get.Header().Get(httplib.HeaderETag)
	call(
		user,
		http.MethodPut,
		draftURL,
		`{"schema_version":2,"tabs":[]}`,
		http.StatusUnprocessableEntity,
	)

	first := call(user, http.MethodPut, draftURL, workspace, http.StatusOK)
	conflict := call(
		user,
		http.MethodPut,
		draftURL,
		namedWorkspace,
		http.StatusConflict,
	)
	checkExplorationConflict(
		t,
		conflict.Body.Bytes(),
		first.Header().Get(httplib.HeaderETag),
	)

	admin := authClient{bearer: other, etag: user.etag}
	call(admin, http.MethodPut, draftURL, workspace, http.StatusBadRequest)
	require.JSONEq(
		t,
		"null",
		call(admin, http.MethodGet, draftURL, "", http.StatusOK).Body.String(),
	)

	user.etag = first.Header().Get(httplib.HeaderETag)

	changed := strings.Replace(workspace, "320", "600", 1)
	call(user, http.MethodPut, draftURL, changed, http.StatusOK)

	restored := newAuthCall(
		t,
		pool,
	)(
		user,
		http.MethodGet,
		draftURL,
		"",
		http.StatusOK,
	)
	validateOpenAPIResponse(t, "GET "+draftURL, restored)
	require.JSONEq(t, changed, restored.Body.String())
}

func TestPostgresExplorationSharing(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	_, token := fixture.account(t, auth.RoleViewer)
	readerID, bearer := fixture.account(t, auth.RoleAdmin)
	owner, reader := authClient{bearer: token}, authClient{bearer: bearer}
	call := newAuthCall(t, pool)
	call(
		authClient{},
		http.MethodPost,
		explorationsURL,
		namedWorkspace,
		http.StatusUnauthorized,
	)
	call(
		owner,
		http.MethodPost,
		explorationsURL,
		workspace,
		http.StatusUnprocessableEntity,
	)

	created := call(
		owner,
		http.MethodPost,
		explorationsURL,
		namedWorkspace,
		http.StatusCreated,
	)
	validateOpenAPIResponse(t, "POST "+explorationsURL, created)

	var doc struct {
		ID       uuid.UUID       `json:"id"`
		Owner    uuid.UUID       `json:"owner_id"`
		Version  int             `json:"version"`
		Document json.RawMessage `json:"document"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &doc))

	url := explorationsURL + "/" + doc.ID.String()
	require.Equal(t, url, created.Header().Get(httplib.Location))

	access := url + "/access"

	owner.etag = created.Header().Get(httplib.HeaderETag)

	grants := fmt.Sprintf(
		`{"users":[{"id":%q,"level":"view"}],"groups":[]}`,
		readerID,
	)
	share := call(owner, http.MethodPut, access, grants, http.StatusOK)
	conflict := call(owner, http.MethodPut, access, grants, http.StatusConflict)
	checkExplorationConflict(
		t,
		conflict.Body.Bytes(),
		share.Header().Get(httplib.HeaderETag),
	)

	owner.etag = share.Header().Get(httplib.HeaderETag)

	permissions := call(owner, http.MethodGet, access, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+explorationPath+"/access", permissions)
	require.JSONEq(t, grants, permissions.Body.String())

	second := strings.Replace(namedWorkspace, "review", "approved", 1)
	saved := call(owner, http.MethodPut, url, second, http.StatusOK)
	validateOpenAPIResponse(t, "PUT "+explorationPath, saved)

	conflict = call(owner, http.MethodPut, url, workspace, http.StatusConflict)
	checkExplorationConflict(
		t,
		conflict.Body.Bytes(),
		saved.Header().Get(httplib.HeaderETag),
	)
	call(reader, http.MethodPut, url, workspace, http.StatusNotFound)
	call(reader, http.MethodPut, access, "{}", http.StatusNotFound)

	owner.etag = saved.Header().Get(httplib.HeaderETag)

	current := call(reader, http.MethodGet, url, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+explorationPath, current)

	reader.etag = current.Header().Get(httplib.HeaderETag)
	require.Equal(t, owner.etag, reader.etag)
	call(reader, http.MethodPut, url, namedWorkspace, http.StatusNotFound)
	call(reader, http.MethodGet, access, "", http.StatusNotFound)
	call(reader, http.MethodPut, access, grants, http.StatusNotFound)

	list := call(
		reader,
		http.MethodGet,
		url+"/versions?offset=1",
		"",
		http.StatusOK,
	)
	validateOpenAPIResponse(t, "GET "+explorationPath+"/versions", list)

	var history struct {
		Total int `json:"total"`
		Items []struct {
			Version int `json:"version"`
		} `json:"items"`
	}

	require.NoError(t, json.Unmarshal(list.Body.Bytes(), &history))
	require.Equal(t, 2, history.Total)
	require.Len(t, history.Items, 1)
	require.Equal(t, 1, history.Items[0].Version)

	original := call(
		reader,
		http.MethodGet,
		url+"/versions/1",
		"",
		http.StatusOK,
	)
	validateOpenAPIResponse(
		t,
		"GET "+explorationPath+"/versions/{version}",
		original,
	)
	require.NoError(t, json.Unmarshal(original.Body.Bytes(), &doc))
	require.JSONEq(t, namedWorkspace, string(doc.Document))
	call(reader, http.MethodGet, url+"/versions/0", "", http.StatusBadRequest)
	call(
		reader,
		http.MethodGet,
		url+"/versions?offset=-1",
		"",
		http.StatusBadRequest,
	)

	copyResponse := call(
		reader,
		http.MethodPost,
		url+"/copy",
		"",
		http.StatusCreated,
	)
	validateOpenAPIResponse(t, "POST "+explorationPath+"/copy", copyResponse)
	require.NoError(t, json.Unmarshal(copyResponse.Body.Bytes(), &doc))
	require.Equal(t, readerID, doc.Owner)
	require.Equal(t, 1, doc.Version)
	require.JSONEq(t, second, string(doc.Document))
	call(
		owner,
		http.MethodGet,
		explorationsURL+"/"+doc.ID.String(),
		"",
		http.StatusNotFound,
	)
	call(
		owner,
		http.MethodPut,
		access,
		`{"users":[],"groups":[]}`,
		http.StatusOK,
	)

	for _, suffix := range []string{"", "/versions", "/versions/1"} {
		call(reader, http.MethodGet, url+suffix, "", http.StatusNotFound)
	}

	call(reader, http.MethodPost, url+"/copy", "", http.StatusNotFound)
}

func TestPostgresExplorationCollaboration(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	ownerID, token := fixture.account(t, auth.RoleViewer)
	readerID, bearer := fixture.account(t, auth.RoleViewer)
	owner, reader := authClient{bearer: token}, authClient{bearer: bearer}
	call := newAuthCall(t, pool)
	created := call(
		owner,
		http.MethodPost,
		explorationsURL,
		namedWorkspace,
		http.StatusCreated,
	)
	url := created.Header().Get(httplib.Location)
	comments := url + "/versions/1/comments"

	const (
		pattern = explorationPath + "/versions/{version}/comments"
		input   = `{"tab_id":"sales","text":"Review totals"}`
	)

	empty := call(reader, http.MethodGet, explorationsURL, "", http.StatusOK)
	require.JSONEq(t, `{"items":[],"total":0}`, empty.Body.String())
	call(
		reader,
		http.MethodGet,
		explorationsURL+"?offset=2147483648",
		"",
		http.StatusBadRequest,
	)
	call(reader, http.MethodGet, comments, "", http.StatusNotFound)
	call(
		owner,
		http.MethodGet,
		url+"/versions/0/comments",
		"",
		http.StatusBadRequest,
	)
	call(owner, http.MethodGet, comments+"?limit=0", "", http.StatusBadRequest)
	call(
		owner,
		http.MethodPost,
		comments+"?q=test",
		input,
		http.StatusBadRequest,
	)
	call(
		owner,
		http.MethodPost,
		comments,
		`{"tab_id":"sales","step_id":"missing","text":"check"}`,
		http.StatusUnprocessableEntity,
	)
	call(
		owner,
		http.MethodPost,
		comments,
		`{"tab_id":"sales","text":" "}`,
		http.StatusUnprocessableEntity,
	)

	owner.etag = created.Header().Get(httplib.HeaderETag)

	grants := fmt.Sprintf(
		`{"users":[{"id":%q,"level":"view"}],"groups":[]}`,
		readerID,
	)
	share := call(owner, http.MethodPut, url+"/access", grants, http.StatusOK)

	list := call(
		reader,
		http.MethodGet,
		explorationsURL+"?limit=1",
		"",
		http.StatusOK,
	)
	validateOpenAPIResponse(t, "GET "+explorationsURL, list)
	require.JSONEq(t, fmt.Sprintf(
		`{"items":[{"id":%q,"owner_id":%q,"level":"view","name":"Sales","version":1}],"total":1}`,
		strings.TrimPrefix(url, explorationsURL+"/"),
		ownerID,
	), list.Body.String())

	call(reader, http.MethodPost, comments, input, http.StatusNotFound)

	added := call(owner, http.MethodPost, comments, input, http.StatusCreated)
	validateOpenAPIResponse(t, "POST "+pattern, added)
	require.Contains(t, added.Body.String(), ownerID.String())

	got := call(reader, http.MethodGet, comments, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+pattern, got)
	require.JSONEq(
		t,
		`{"items":[`+added.Body.String()+`],"total":1}`,
		got.Body.String(),
	)

	owner.etag = share.Header().Get(httplib.HeaderETag)
	call(
		owner,
		http.MethodPut,
		url+"/access",
		`{"users":[],"groups":[]}`,
		http.StatusOK,
	)
	call(reader, http.MethodGet, comments, "", http.StatusNotFound)
	require.JSONEq(
		t,
		empty.Body.String(),
		call(
			reader,
			http.MethodGet,
			explorationsURL,
			"",
			http.StatusOK,
		).Body.String(),
	)
}

func TestPostgresExplorationGroupRemoval(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, testMigrations)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	adminID, token := fixture.account(t, auth.RoleAdmin)
	_, ownerToken := fixture.account(t, auth.RoleEditor)
	admin, owner := authClient{bearer: token}, authClient{bearer: ownerToken}
	group := uuid.New()
	_, err := pool.Exec(
		t.Context(),
		`insert into access_groups(id,name,name_norm) values ($1,'Staff','staff')`,
		group,
	)
	require.NoError(t, err)

	call := newAuthCall(t, pool)
	saved := call(
		owner,
		http.MethodPost,
		explorationsURL,
		namedWorkspace,
		http.StatusCreated,
	)
	url := saved.Header().Get(httplib.Location)

	owner.etag = saved.Header().Get(httplib.HeaderETag)

	grants := fmt.Sprintf(
		`{"users":[],"groups":[{"id":%q,"level":"edit"}]}`,
		group,
	)
	shared := call(owner, http.MethodPut, url+"/access", grants, http.StatusOK)
	validateOpenAPIResponse(t, "PUT "+explorationPath+"/access", shared)

	path := "/api/v1/groups/" + group.String()
	impact := call(
		admin,
		http.MethodGet,
		path+"/removal-impact",
		"",
		http.StatusOK,
	)
	validateOpenAPIResponse(
		t,
		"GET /api/v1/groups/{group_id}/removal-impact",
		impact,
	)
	require.Contains(t, impact.Body.String(), `"kind":"exploration"`)
	require.NotContains(t, impact.Body.String(), "Sales")

	admin.etag = impact.Header().Get(httplib.HeaderETag)
	_, err = pool.Exec(
		t.Context(),
		"insert into account_groups(account_id,group_id) values ($1,$2)",
		adminID,
		group,
	)
	require.NoError(t, err)
	call(admin, http.MethodDelete, path, "", http.StatusConflict)

	visible := call(
		admin,
		http.MethodGet,
		path+"/removal-impact",
		"",
		http.StatusOK,
	)
	require.Contains(t, visible.Body.String(), "Sales")

	admin.etag = visible.Header().Get(httplib.HeaderETag)
	call(admin, http.MethodDelete, path, "", http.StatusNoContent)

	after := call(owner, http.MethodGet, url+"/access", "", http.StatusOK)
	require.JSONEq(t, `{"users":[],"groups":[]}`, after.Body.String())
	require.NotEqual(
		t,
		shared.Header().Get(httplib.HeaderETag),
		after.Header().Get(httplib.HeaderETag),
	)
}

func checkExplorationConflict(t *testing.T, body []byte, tag string) {
	t.Helper()

	var conflict httplib.HTTPError

	require.NoError(t, json.Unmarshal(body, &conflict))
	require.Equal(t, tag, conflict.ETag)
	require.Positive(t, conflict.Revision)
}
