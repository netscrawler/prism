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

func TestPostgresDashboardCatalog(t *testing.T) {
	t.Parallel()

	const (
		list    = "/api/v1/dashboards"
		detail  = list + "/{id}"
		initial = `{"name":"A","description":"Sales","definition":{"schema_version":2,"panels":[{"id":"private_panel"}],"items":[{"panel":"private_panel"}]}}`
		invalid = `{"name":"Broken","definition":{"schema_version":2,"panels":[{"id":"missing"}]}}`
		private = `{"owner_id":%q,"everyone":null,"users":[],"groups":[]}`
	)

	f := newScriptHTTPFixture(t)
	ownerID, owner := f.account(t, auth.RoleEditor)
	editorID, editor := f.account(t, auth.RoleEditor)
	publisherID, publisher := f.account(t, auth.RoleEditor)
	memberID, member := f.account(t, auth.RoleEditor)
	viewerID, viewer := f.account(t, auth.RoleViewer)
	_, other := f.account(t, auth.RoleEditor)
	_, admin := f.account(t, auth.RoleAdmin)

	get := func(token, path string, status int) *httptest.ResponseRecorder {
		t.Helper()

		return f.call(t, token, http.MethodGet, path, "", "", status)
	}

	get("", list, 401)
	get(admin, list+"?published=bad", 400)
	get(admin, list+"?published=true&published=false", 400)
	f.call(t, viewer, http.MethodPost, list, initial, "", 403)
	f.call(t, owner, http.MethodPost, list, invalid, "", 422)
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		get(admin, list, 200).Body.String(),
	)

	created := f.call(t, owner, http.MethodPost, list, initial, "", 201)
	validateOpenAPIResponse(t, "POST "+list, created)

	var result struct {
		ID uuid.UUID `json:"id"`
	}

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &result))
	require.NotEqual(t, uuid.Nil, result.ID)

	path := list + "/" + result.ID.String()
	require.Equal(t, path, created.Header().Get(httplib.Location))

	draft, access, archive := path+"/draft", path+"/access", path+"/archive"
	tag := created.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, tag)
	f.call(
		t,
		owner,
		http.MethodPut,
		draft,
		strings.Replace(initial, `"Sales"`, "null", 1),
		tag,
		400,
	)
	get(other, path, 404)
	get(other, draft, 404)
	get(other, access, 404)
	f.call(t, other, http.MethodPut, access, "{}", "", 404)
	f.call(t, other, http.MethodPut, draft, initial, "", 404)
	f.call(t, other, http.MethodPost, archive, "", "", 404)

	rights := get(admin, access, 200)
	validateOpenAPIResponse(t, "GET "+detail+"/access", rights)
	require.JSONEq(t, fmt.Sprintf(private, ownerID), rights.Body.String())
	require.Equal(t, tag, rights.Header().Get(httplib.HeaderETag))

	group := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into access_groups(id,name,name_norm) values ($1,'a','a')`,
		group,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		`insert into account_groups(account_id,group_id) values ($1,$3),($2,$3)`,
		memberID,
		publisherID,
		group,
	)
	require.NoError(t, err)

	grants := fmt.Sprintf(`{"owner_id":%q,"everyone":"view","users":[
		{"id":%q,"level":"edit"},{"id":%q,"level":"publish"},{"id":%q,"level":"manage"}],
		"groups":[{"id":%q,"level":"export"}]}`, ownerID, editorID, publisherID, viewerID, group)
	f.call(t, owner, http.MethodPut, access, grants, "", 428)
	f.call(
		t,
		owner,
		http.MethodPut,
		access,
		strings.Replace(grants, "publish", "bad", 1),
		tag,
		422,
	)
	f.call(
		t,
		owner,
		http.MethodPut,
		access,
		fmt.Sprintf(private, viewerID),
		tag,
		422,
	)

	saved := f.call(t, owner, http.MethodPut, access, grants, tag, 204)
	f.call(t, owner, http.MethodPut, access, grants, tag, 409)
	f.call(t, owner, http.MethodPut, draft, initial, tag, 409)
	f.call(t, owner, http.MethodPost, archive, "", tag, 409)

	tag = saved.Header().Get(httplib.HeaderETag)

	for _, token := range []string{other, member, viewer} {
		get(token, path, 404)
		require.JSONEq(
			t,
			`{"items":[],"total":0}`,
			get(token, list, 200).Body.String(),
		)
	}

	get(other, draft, 404)
	get(member, access, 404)

	saved = f.call(t, publisher, http.MethodPost, path+"/publish", "", tag, 204)
	tag = saved.Header().Get(httplib.HeaderETag)

	const item = `{"id":%q,"name":"A","description":"Sales","level":%q}`

	for token, level := range map[string]string{
		other: "view", member: "export", viewer: "export", editor: "edit",
		publisher: "publish", owner: "manage", admin: "manage",
	} {
		card := get(token, path, 200)
		require.JSONEq(
			t,
			fmt.Sprintf(item, result.ID, level),
			card.Body.String(),
		)
	}

	validateOpenAPIResponse(t, "GET "+detail, get(other, path, 200))
	f.call(
		t,
		admin,
		http.MethodPost,
		list,
		strings.Replace(initial, "A", "0", 1),
		"",
		201,
	)
	f.call(
		t,
		publisher,
		http.MethodPost,
		list,
		strings.Replace(initial, "A", "B", 1),
		"",
		201,
	)

	page := get(publisher, list+"?limit=1", 200)
	validateOpenAPIResponse(t, "GET "+list, page)
	require.JSONEq(
		t,
		`{"items":[`+fmt.Sprintf(item, result.ID, "publish")+`],"total":2}`,
		page.Body.String(),
	)

	transfer := fmt.Sprintf(private, editorID)
	for _, token := range []string{other, member, viewer, editor, publisher} {
		get(token, access, 403)
		f.call(t, token, http.MethodPut, access, transfer, tag, 403)
		f.call(t, token, http.MethodPost, archive, "", tag, 403)
	}

	for _, token := range []string{other, member, viewer} {
		get(token, draft, 403)
		f.call(t, token, http.MethodPut, draft, initial, tag, 403)
	}

	current := get(owner, draft, 200)
	validateOpenAPIResponse(t, "GET "+detail+"/draft", current)
	require.JSONEq(t, initial, current.Body.String())

	for i, token := range []string{owner, editor, publisher} {
		name := fmt.Sprintf("sales%d", i)
		body := strings.NewReplacer("A", name, "private_panel", "private_panel"+name).
			Replace(initial)

		saved = f.call(t, token, http.MethodPut, draft, body, tag, 204)
		tag = saved.Header().Get(httplib.HeaderETag)
		f.call(t, token, http.MethodPut, draft, invalid, tag, 422)
		require.JSONEq(t, body, get(token, draft, 200).Body.String())
		require.JSONEq(
			t,
			fmt.Sprintf(item, result.ID, "view"),
			get(other, path, 200).Body.String(),
		)
	}

	require.JSONEq(
		t,
		`{"items":[`+fmt.Sprintf(item, result.ID, "export")+`],"total":1}`,
		get(member, list+"?limit=1", 200).Body.String(),
	)

	require.JSONEq(
		t,
		`{"items":[`+fmt.Sprintf(item, result.ID, "manage")+`],"total":1}`,
		get(admin, list+"?published=true&limit=1", 200).Body.String(),
	)

	onlyGroup := strings.Replace(grants, `"view"`, "null", 1)

	saved = f.call(t, owner, http.MethodPut, access, onlyGroup, tag, 204)
	tag = saved.Header().Get(httplib.HeaderETag)

	get(member, path, 200)

	_, err = f.pool.Exec(
		t.Context(),
		"delete from account_groups where account_id=$1",
		memberID,
	)
	require.NoError(t, err)
	get(member, path, 404)

	groupPath := "/api/v1/groups/" + group.String()
	impactPath := groupPath + "/removal-impact"
	impact := get(admin, impactPath, 200)

	var removal auth.GroupRemovalImpact

	require.NoError(t, json.Unmarshal(impact.Body.Bytes(), &removal))
	require.Equal(
		t,
		[]auth.GroupAssignment{{Kind: "dashboard", Name: "sales2"}},
		removal.Assignments,
	)

	groupTag := impact.Header().Get(httplib.HeaderETag)
	changed := strings.Replace(onlyGroup, "export", "edit", 1)

	saved = f.call(t, owner, http.MethodPut, access, changed, tag, 204)
	tag = saved.Header().Get(httplib.HeaderETag)

	f.call(t, admin, http.MethodDelete, groupPath, "", groupTag, 409)

	groupTag = get(admin, impactPath, 200).Header().Get(httplib.HeaderETag)
	f.call(t, admin, http.MethodDelete, groupPath, "", groupTag, 204)
	f.call(t, owner, http.MethodPut, access, transfer, tag, 409)

	tag = get(owner, access, 200).Header().Get(httplib.HeaderETag)

	saved = f.call(t, owner, http.MethodPut, access, transfer, tag, 204)
	tag = saved.Header().Get(httplib.HeaderETag)

	get(owner, path, 404)
	require.JSONEq(t, transfer, get(editor, access, 200).Body.String())
	f.call(t, editor, http.MethodPost, archive, "", "", 428)

	archived := f.call(t, editor, http.MethodPost, archive, "", tag, 204)
	require.NotEmpty(t, archived.Header().Get(httplib.HeaderETag))
	require.JSONEq(
		t,
		`{"items":[],"total":0}`,
		get(editor, list, 200).Body.String(),
	)
	get(admin, path, 404)
	get(editor, draft, 404)
	get(editor, access, 404)
	f.call(t, editor, http.MethodPut, draft, initial, tag, 404)
	f.call(t, editor, http.MethodPut, access, grants, tag, 404)
	f.call(t, editor, http.MethodPost, archive, "", tag, 404)

	var writes, leaks int

	err = f.pool.QueryRow(t.Context(), `select count(*) filter (where result='success'),
	count(*) filter (where details::text like '%private_panel%')
	from audit_events where object_type='dashboard' and object_key=$1`, result.ID.String()).
		Scan(&writes, &leaks)
	require.NoError(t, err)
	require.Equal(t, 10, writes)
	require.Zero(t, leaks)
}
