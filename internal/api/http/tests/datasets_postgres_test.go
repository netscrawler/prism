package tests

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	datasetPath = "/api/v1/datasets"
)

func TestPostgresDatasetCatalog(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	editorID, editor := f.account(t, auth.RoleEditor)
	memberID, member := f.account(t, auth.RoleEditor)
	viewerID, viewer := f.account(t, auth.RoleViewer)
	_, other := f.account(t, auth.RoleEditor)
	_, admin := f.account(t, auth.RoleAdmin)
	id, group, second := uuid.New(), uuid.New(), uuid.New()
	path := datasetPath + "/" + id.String()
	access := path + "/access"
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := f.pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	exec(
		`insert into access_groups(id,name,name_norm) values ($1,'a','a'),($2,'b','b')`,
		group,
		second,
	)
	exec(
		`insert into account_groups(account_id,group_id) values ($1,$4),($2,$4),($2,$5),($3,$4)`,
		editorID,
		memberID,
		viewerID,
		group,
		second,
	)

	const draft = `{"schema_version":2,"parameters":[{"name":"city","type":"string","required":true,"default":"SECRET"}],
 "nodes":[{"id":"a","component":"src.postgres","connection":"pg","properties":{"query":"SECRET","nested":{"password":"SECRET"}}},
 {"id":"b","component":"xf.sql","inputs":["a"],"output":"sales","properties":{"sql":"SECRET"}}],
 "outputs":[{"node":"b","table":"sales"}],"x-ui":{"token":"SECRET"}}`

	exec(`insert into datasets(id,name,description,owner_id,draft) values
 ($1,'A','Sales',$2,$3),($4,'B','Mine',$5,$3),($6,'0','Hidden',$2,$3)`, id, ownerID, draft, uuid.New(), memberID, uuid.New())

	get := func(token, url string, status int) *httptest.ResponseRecorder {
		t.Helper()

		rec := f.call(t, token, http.MethodGet, url, "", "", status)
		require.NotContains(t, rec.Body.String(), "SECRET")

		return rec
	}
	put := func(token, body, etag string, status int) {
		t.Helper()
		f.call(t, token, http.MethodPut, access, body, etag, status)
	}

	get("", datasetPath, 401)
	get(other, path, 404)
	get(other, access, 404)
	get(viewer, access, 403)
	get(owner, datasetPath+"?q=test", 400)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		get(other, datasetPath, 200).Body.String(),
	)
	get(admin, access, 200)

	initial := get(owner, access, 200)
	validateOpenAPIResponse(t, "GET "+datasetPath+"/{id}/access", initial)

	etag := initial.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, etag)

	grant := fmt.Sprintf(
		`{"owner_id":%q,"everyone":"use","users":[{"id":%q,"level":"edit"}],
 "groups":[{"id":%q,"level":"view"},{"id":%q,"level":"view"}]}`,
		ownerID,
		editorID,
		group,
		second,
	)
	put(other, grant, "", 404)
	put(other, grant, etag, 404)
	put(
		owner,
		fmt.Sprintf(`{"owner_id":%q,"users":[],"groups":[]}`, ownerID),
		etag,
		422,
	)
	put(owner, grant, "", 428)
	put(owner, grant, "bad", 400)
	put(owner, grant, etag, 204)
	put(owner, grant, etag, 409)
	put(owner, "{}", etag, 409)
	put(editor, "{}", "", 403)
	put("", "{", "", 400)

	page := get(member, datasetPath+"?limit=1", 200)
	validateOpenAPIResponse(t, "GET "+datasetPath, page)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"items":[{"id":%q,"name":"A","description":"Sales","level":"view"}],"total":2}`,
			id,
		),
		page.Body.String(),
	)
	require.JSONEq(
		t,
		`{"items":[],"total":2}`,
		get(member, datasetPath+"?offset=3", 200).Body.String(),
	)

	use := get(other, path, 200)
	validateOpenAPIResponse(t, "GET "+datasetPath+"/{id}", use)
	require.JSONEq(
		t,
		fmt.Sprintf(
			`{"id":%q,"name":"A","description":"Sales","level":"use"}`,
			id,
		),
		use.Body.String(),
	)

	for token, level := range map[string]string{member: "view", editor: "edit", owner: "manage", admin: "manage"} {
		rec := get(token, path, 200)
		validateOpenAPIResponse(t, "GET "+datasetPath+"/{id}", rec)
		require.JSONEq(
			t,
			fmt.Sprintf(
				`{"id":%q,"name":"A","description":"Sales","level":%q,"graph":{
  "schema_version":2,"parameters":[{"name":"city","type":"string","required":true}],
  "nodes":[{"id":"a","component":"src.postgres","connection":"pg"},{"id":"b","component":"xf.sql","inputs":["a"],"output":"sales"}],
  "outputs":[{"node":"b","table":"sales"}]}}`,
				id,
				level,
			),
			rec.Body.String(),
		)
	}

	current := get(owner, access, 200)
	require.Contains(t, current.Body.String(), editorID.String())

	etag = current.Header().Get(httplib.HeaderETag)
	for _, token := range []string{other, member, editor, viewer} {
		get(token, access, 403)
		put(token, grant, etag, 403)
	}

	manage := fmt.Sprintf(
		`{"owner_id":%q,"everyone":null,"users":[],"groups":[{"id":%q,"level":"manage"}]}`,
		ownerID,
		group,
	)
	put(owner, manage, etag, 204)
	require.Contains(t, get(viewer, path, 200).Body.String(), `"level":"view"`)
	get(viewer, access, 403)
	get(member, access, 200)
	exec("delete from account_groups where account_id=$1", memberID)
	get(member, path, 404)

	etag = get(editor, access, 200).Header().Get(httplib.HeaderETag)

	transfer := fmt.Sprintf(
		`{"owner_id":%q,"everyone":null,"users":[],"groups":[]}`,
		memberID,
	)
	put(editor, transfer, etag, 204)
	get(owner, path, 404)
	get(editor, access, 404)
	require.JSONEq(t, transfer, get(member, access, 200).Body.String())
	require.Contains(t, get(member, path, 200).Body.String(), "sales")

	var events int

	require.NoError(
		t,
		f.pool.QueryRow(t.Context(), `select count(*) from audit_events where action='dataset.access' and result='success' and details::text not like '%SECRET%'`).
			Scan(&events),
	)
	require.Equal(t, 3, events)

	beforeDelete := get(admin, access, 200)

	exec("delete from accounts where id=$1", memberID)

	orphan := get(admin, access, 200)
	require.NotEqual(
		t,
		beforeDelete.Header().Get(httplib.HeaderETag),
		orphan.Header().Get(httplib.HeaderETag),
	)
	require.JSONEq(
		t,
		`{"owner_id":null,"everyone":null,"users":[],"groups":[]}`,
		orphan.Body.String(),
	)
}

func TestPostgresDatasetInvalidAssignments(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)

	f.csrfBySession = make(map[string]string)

	ownerID, owner := f.account(t, auth.RoleEditor)
	viewerID, _ := f.account(t, auth.RoleViewer)
	id := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into datasets(id,name,description,owner_id,draft) values ($1,'A','Sales',$2,'{}')`,
		id,
		ownerID,
	)
	require.NoError(t, err)

	url := datasetPath + "/" + id.String() + "/access"
	before := f.call(t, owner, http.MethodGet, url, "", "", 200)
	etag := before.Header().Get(httplib.HeaderETag)
	assignment := func(id uuid.UUID) string {
		return fmt.Sprintf(`{"id":%q,"level":"view"}`, id)
	}
	user := assignment(viewerID)
	missing := assignment(uuid.New())

	for _, tc := range []struct {
		owner                   uuid.UUID
		everyone, users, groups string
	}{
		{uuid.New(), "null", "", ""},
		{viewerID, "null", "", ""},
		{ownerID, `"invalid"`, "", ""},
		{ownerID, "null", user + "," + user, ""},
		{ownerID, "null", missing, ""},
		{ownerID, "null", user, missing},
	} {
		body := fmt.Sprintf(
			`{"owner_id":%q,"everyone":%s,"users":[%s],"groups":[%s]}`,
			tc.owner,
			tc.everyone,
			tc.users,
			tc.groups,
		)
		f.call(t, owner, http.MethodPut, url, body, etag, 422)
	}

	// Удаление адресата держит блокировку учётки до каскадного снятия прав.
	tx, err := f.pool.Begin(t.Context())
	require.NoError(t, err)
	t.Cleanup(func() { _ = tx.Rollback(t.Context()) })

	_, err = tx.Exec(
		t.Context(),
		"select id from accounts where id=$1 for update",
		viewerID,
	)
	require.NoError(t, err)

	body := fmt.Sprintf(
		`{"owner_id":%q,"everyone":null,"users":[%s],"groups":[]}`,
		ownerID,
		user,
	)
	f.call(t, owner, http.MethodPut, url, body, etag, 422)
	require.NoError(t, tx.Rollback(t.Context()))

	after := f.call(t, owner, http.MethodGet, url, "", "", 200)
	require.Equal(t, etag, after.Header().Get(httplib.HeaderETag))
	require.JSONEq(t, before.Body.String(), after.Body.String())
	f.call(t, owner, http.MethodPut, url, before.Body.String(), etag, 204)
}
