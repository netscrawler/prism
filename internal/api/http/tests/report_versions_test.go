package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReportRollbackBodyBeforeAuthentication(t *testing.T) {
	t.Parallel()

	server := newServer()
	path := "/api/v1/reports/" + uuid.NewString() + "/rollback"

	for _, tt := range []struct {
		body, contentType string
		status            int
	}{
		{`{"version":1}`, "application/json", http.StatusUnauthorized},
		{`{"version":1}`, "text/plain", http.StatusUnsupportedMediaType},
		{`{}`, "application/json", http.StatusBadRequest},
		{`{"version":0}`, "application/json", http.StatusBadRequest},
		{`{"version":null}`, "application/json", http.StatusBadRequest},
		{`{"version":2147483648}`, "application/json", http.StatusBadRequest},
		{`{"version":1,"version":2}`, "application/json", http.StatusBadRequest},
		{`{"version":1,"comment":null}`, "application/json", http.StatusBadRequest},
		{`{"version":1,"dsl":{}}`, "application/json", http.StatusBadRequest},
		{strings.Repeat(" ", 1025), "application/json", http.StatusRequestEntityTooLarge},
	} {
		req := httptest.NewRequest(
			http.MethodPost,
			path,
			strings.NewReader(tt.body),
		)
		req.Header.Set(httplib.ContentType, tt.contentType)

		rec := httptest.NewRecorder()
		server.Router().Mux().ServeHTTP(rec, req)
		require.Equal(
			t,
			tt.status,
			rec.Code,
			"body %q: %s",
			tt.body,
			rec.Body.String(),
		)
	}
}

func TestPostgresReportVersions(t *testing.T) {
	t.Parallel()

	f := newReportWriteFixture(t)
	_, err := f.pool.Exec(t.Context(), `
		insert into recipients (name, type, remote_path, public_id) values ('outbox', 'smb', 'reports', $1)
	`, uuid.New())
	require.NoError(t, err)

	_, err = f.pool.Exec(
		t.Context(),
		"update delivery_access set owner_id=$1 where resource in ('recipient','cron')",
		f.actor.AccountID,
	)
	require.NoError(t, err)

	created := f.call(
		t,
		http.MethodPost,
		reportWritePath,
		reportWriteBody,
		"",
		http.StatusCreated,
	)
	path, etag1 := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)
	reportID := strings.TrimPrefix(path, reportWritePath+"/")

	body2 := strings.Replace(
		reportWriteBody,
		`"number":1e200000`,
		`"number":2e200000,"detail":null`,
		1,
	)

	body2 = strings.Replace(
		body2,
		`"nodes":[`,
		`"recipients":["outbox"],"nodes":[`,
		1,
	)

	updated := f.call(t, http.MethodPut, path, body2, etag1, http.StatusOK)
	body3 := strings.Replace(
		reportWriteBody,
		`"evaluation":"true"`,
		`"active":true,"evaluation":"true"`,
		1,
	)

	updated = f.call(
		t,
		http.MethodPut,
		path,
		body3,
		updated.Header().Get(httplib.HeaderETag),
		http.StatusOK,
	)

	etag3 := updated.Header().Get(httplib.HeaderETag)

	versions := path + "/versions"
	page := f.call(
		t,
		http.MethodGet,
		versions+"?limit=2&offset=1",
		"",
		"",
		http.StatusOK,
	)

	var history httplib.List[struct {
		Version   int             `json:"version"`
		CreatedAt string          `json:"created_at"`
		Comment   string          `json:"comment"`
		DSL       json.RawMessage `json:"dsl"`
		Author    struct {
			ID    uuid.UUID `json:"id"`
			Login string    `json:"login"`
		} `json:"author"`
	}]

	require.NoError(t, json.Unmarshal(page.Body.Bytes(), &history))
	require.Equal(t, 3, history.Total)
	require.Len(t, history.Items, 2)
	require.Equal(t, 2, history.Items[0].Version)
	require.Equal(t, 1, history.Items[1].Version)
	require.Equal(t, f.actor.AccountID, history.Items[1].Author.ID)
	require.Equal(t, f.actor.Login, history.Items[1].Author.Login)
	require.Equal(t, "first note", history.Items[1].Comment)
	require.Regexp(t, `T\d\d:\d\d:\d\d\.\d{3}Z$`, history.Items[1].CreatedAt)
	require.Empty(t, history.Items[1].DSL)

	snapshot := f.call(t, http.MethodGet, versions+"/1", "", "", http.StatusOK)
	validateOpenAPIResponse(
		t,
		"GET /api/v1/reports/{id}/versions/{version}",
		snapshot,
	)
	require.Contains(
		t,
		snapshot.Body.String(),
		`"x-ui":{"note":"\u0000","number":1e200000}`,
	)
	require.NotContains(t, snapshot.Body.String(), `"access":`)

	diffPath := path + "/diff"
	diff := f.call(
		t,
		http.MethodGet,
		diffPath+"?from=1&to=2",
		"",
		"",
		http.StatusOK,
	)
	require.Contains(
		t,
		diff.Body.String(),
		`{"path":"/x-ui/detail","old_present":false,"new_present":true,"old_value":null,"new_value":null}`,
	)
	require.Contains(
		t,
		diff.Body.String(),
		`{"path":"/x-ui/number","old_present":true,"new_present":true,"old_value":1e200000,"new_value":2e200000}`,
	)

	diff = f.call(
		t,
		http.MethodGet,
		diffPath+"?from=1&to=1",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"changes":[]}`, diff.Body.String())

	for _, target := range []string{
		versions + "/999", diffPath + "?from=1&to=999", reportWritePath + "/" + uuid.NewString() + "/versions",
	} {
		f.call(t, http.MethodGet, target, "", "", http.StatusNotFound)
	}

	f.call(
		t,
		http.MethodGet,
		versions+"?limit=%zz",
		"",
		"",
		http.StatusBadRequest,
	)
	f.call(t, http.MethodGet, versions+"/0", "", "", http.StatusBadRequest)
	f.call(
		t,
		http.MethodGet,
		diffPath+"?from=1&from=2&to=1",
		"",
		"",
		http.StatusBadRequest,
	)

	viewer := f

	viewer.actor.Role = auth.RoleViewer
	viewer.actor.Login = "viewer"
	viewer.actor.AccountID = uuid.New()

	rollback := path + "/rollback"

	const rollbackBody = `{"version":1,"comment":"restore first"}`

	viewer.call(t, http.MethodGet, versions, "", "", http.StatusNotFound)
	viewer.call(t, http.MethodGet, versions+"/1", "", "", http.StatusNotFound)
	viewer.call(
		t,
		http.MethodPost,
		rollback,
		rollbackBody,
		etag3,
		http.StatusNotFound,
	)

	groupID := addReportVersionViewer(t, viewer, reportID)
	viewer.call(t, http.MethodGet, versions, "", "", http.StatusForbidden)
	viewer.call(t, http.MethodGet, versions+"/1", "", "", http.StatusForbidden)
	viewer.call(
		t,
		http.MethodGet,
		diffPath+"?from=1&to=2",
		"",
		"",
		http.StatusForbidden,
	)
	viewer.call(
		t,
		http.MethodPost,
		rollback,
		rollbackBody,
		etag3,
		http.StatusForbidden,
	)

	f.call(
		t,
		http.MethodPost,
		rollback,
		rollbackBody,
		"",
		http.StatusPreconditionRequired,
	)

	conflict := f.call(
		t,
		http.MethodPost,
		rollback,
		rollbackBody,
		etag1,
		http.StatusConflict,
	)
	require.Contains(t, conflict.Body.String(), `"error":"version_conflict"`)
	f.call(
		t,
		http.MethodPost,
		rollback,
		`{"version":999}`,
		etag3,
		http.StatusNotFound,
	)

	restored := f.call(
		t,
		http.MethodPost,
		rollback,
		rollbackBody,
		etag3,
		http.StatusOK,
	)
	require.Contains(t, restored.Body.String(), `"version":4`)
	require.Contains(
		t,
		restored.Body.String(),
		`"access":{"all":false,"groups":["`+groupID.String()+`"]}`,
	)
	require.Contains(
		t,
		restored.Body.String(),
		`"x-ui":{"note":"\u0000","number":1e200000}`,
	)

	etag4 := restored.Header().Get(httplib.HeaderETag)
	require.NotEqual(t, etag3, etag4)

	diff = f.call(
		t,
		http.MethodGet,
		diffPath+"?from=1&to=4",
		"",
		"",
		http.StatusOK,
	)
	require.JSONEq(t, `{"changes":[]}`, diff.Body.String())

	snapshot = f.call(t, http.MethodGet, versions+"/4", "", "", http.StatusOK)
	require.Contains(t, snapshot.Body.String(), `"comment":"restore first"`)

	_, err = f.pool.Exec(
		t.Context(),
		"delete from recipients where name = 'outbox'",
	)
	require.NoError(t, err)
	f.call(t, http.MethodGet, versions+"/2", "", "", http.StatusOK)

	invalid := f.call(
		t,
		http.MethodPost,
		rollback,
		`{"version":2}`,
		etag4,
		http.StatusUnprocessableEntity,
	)
	require.Contains(t, invalid.Body.String(), `"code":"recipient_not_found"`)

	identical := f.call(
		t,
		http.MethodPost,
		rollback,
		`{"version":4}`,
		etag4,
		http.StatusOK,
	)
	require.Contains(t, identical.Body.String(), `"version":5`)
	require.NoError(t, f.pool.QueryRow(t.Context(), `
		select count(*) from audit_events where action='report.rollback' and result='success' and object_key=$1
	`, reportID).Scan(&history.Total))
	require.Equal(t, 2, history.Total)

	_, err = f.pool.Exec(
		t.Context(),
		"update reports set archived = true where id = $1",
		reportID,
	)
	require.NoError(t, err)
	f.call(t, http.MethodGet, versions+"/1", "", "", http.StatusOK)

	archived := f.call(
		t,
		http.MethodPost,
		rollback,
		rollbackBody,
		identical.Header().Get(httplib.HeaderETag),
		http.StatusConflict,
	)
	require.Contains(t, archived.Body.String(), `"error":"report_archived"`)
}

func addReportVersionViewer(
	t *testing.T,
	f sharedEntityFixture,
	reportID string,
) uuid.UUID {
	t.Helper()

	groupID := uuid.New()
	_, err := f.pool.Exec(
		t.Context(),
		"update reports set group_mask=3 where id=$1",
		reportID,
	)
	require.NoError(t, err)

	_, err = f.pool.Exec(t.Context(), `
		with viewer as (
			insert into accounts (id, login, display_name, source, role, password_hash)
			values ($1, 'viewer', 'Viewer', 'local', 'viewer', 'unused') returning id
		), grp as (
			insert into access_groups (id, name, name_norm) values ($2, 'Sales', 'sales') returning id
		), membership as (
			insert into account_groups (account_id, group_id) select viewer.id, grp.id from viewer, grp
		)
		insert into report_access_groups (report_id, group_id) select $3, grp.id from grp
	`, f.actor.AccountID, groupID, reportID)
	require.NoError(t, err)

	return groupID
}
