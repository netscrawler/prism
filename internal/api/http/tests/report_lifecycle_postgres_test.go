package tests

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportLifecycle(t *testing.T) {
	t.Parallel()

	editor := newReportWriteFixture(t)
	created := editor.call(
		t,
		http.MethodPost,
		reportWritePath,
		reportWriteBody,
		"",
		http.StatusCreated,
	)
	path, etag := created.Header().
		Get(httplib.Location),
		created.Header().
			Get(httplib.HeaderETag)

	acl := editor.call(t, http.MethodGet, path+"/access", "", "", http.StatusOK)
	require.Equal(t, etag, acl.Header().Get(httplib.HeaderETag))
	require.Contains(t, acl.Body.String(), `"group_ids":[]`)

	writeACL := fmt.Sprintf(
		`{"owner_id":%q,"owner":{"view":true,"use":true,"edit":true},"groups":{"view":false,"use":false,"edit":false},"everyone":{"view":true,"use":false,"edit":false},"group_ids":[]}`,
		editor.actor.AccountID,
	)
	editor.call(
		t,
		http.MethodPut,
		path+"/access",
		writeACL,
		etag,
		http.StatusForbidden,
	)
	editor.call(
		t,
		http.MethodPut,
		path+"/access",
		`{"all":false,"groups":null}`,
		etag,
		http.StatusBadRequest,
	)

	reportID := strings.TrimPrefix(path, reportWritePath+"/")
	_, err := editor.pool.Exec(
		t.Context(),
		"update reports set everyone_mask = 1 where id = $1",
		reportID,
	)
	require.NoError(t, err)

	editor.call(
		t,
		http.MethodPut,
		path+"/access",
		strings.Replace(
			writeACL,
			`"everyone":{"view":true`,
			`"everyone":{"view":false`,
			1,
		),
		etag,
		http.StatusNoContent,
	)

	access := editor.call(t, http.MethodGet, path, "", "", http.StatusOK)
	require.Contains(t, access.Body.String(), `"version":1`)
	require.Contains(t, access.Body.String(), `"scheduler":`)
	require.NotEqual(t, etag, access.Header().Get(httplib.HeaderETag))

	var all bool

	require.NoError(t, editor.pool.QueryRow(
		t.Context(),
		"select everyone_mask<>0 from reports where id = $1",
		reportID,
	).Scan(&all))
	require.False(t, all)

	editor.call(
		t,
		http.MethodPost,
		path+"/archive",
		`{}`,
		etag,
		http.StatusConflict,
	)

	etag = access.Header().Get(httplib.HeaderETag)
	editor.call(
		t,
		http.MethodPost,
		path+"/archive",
		`null`,
		etag,
		http.StatusBadRequest,
	)
	editor.call(
		t,
		http.MethodPost,
		path+"/archive",
		`{}`,
		"",
		http.StatusPreconditionRequired,
	)

	archived := editor.call(
		t,
		http.MethodPost,
		path+"/archive",
		`{}`,
		etag,
		http.StatusOK,
	)
	require.Contains(t, archived.Body.String(), `"archived":true`)

	archiveETag := archived.Header().Get(httplib.HeaderETag)
	editor.call(
		t,
		http.MethodPost,
		path+"/restore",
		`{}`,
		archiveETag,
		http.StatusForbidden,
	)
	editor.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":true}`,
		archiveETag,
		http.StatusForbidden,
	)

	viewer := editor

	viewer.actor.Role = auth.RoleViewer
	viewer.call(
		t,
		http.MethodPost,
		path+"/copy",
		`{"name":"Copy"}`,
		archiveETag,
		http.StatusNotFound,
	)
	editor.call(
		t,
		http.MethodPost,
		path+"/copy",
		`{"name":"Copy","extra":true}`,
		archiveETag,
		http.StatusBadRequest,
	)

	copied := editor.call(
		t,
		http.MethodPost,
		path+"/copy",
		`{"name":"Copy","comment":"new"}`,
		archiveETag,
		http.StatusCreated,
	)
	require.Regexp(
		t,
		`^/reports/[0-9a-f-]{36}$`,
		copied.Header().Get(httplib.Location),
	)
	require.NotEqual(t, path, copied.Header().Get(httplib.Location))
	require.NotEmpty(t, copied.Header().Get(httplib.HeaderETag))
	require.Contains(t, copied.Body.String(), `"active":false`)
	require.Contains(t, copied.Body.String(), `"archived":false`)

	admin := editor

	admin.actor.Role = auth.RoleAdmin

	_, err = admin.pool.Exec(
		t.Context(),
		"update accounts set role = 'admin' where id = $1",
		admin.actor.AccountID,
	)
	require.NoError(t, err)

	restored := admin.call(
		t,
		http.MethodPost,
		path+"/restore",
		`{}`,
		archiveETag,
		http.StatusOK,
	)
	require.Contains(t, restored.Body.String(), `"archived":false`)

	restoredETag := restored.Header().Get(httplib.HeaderETag)
	admin.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":true}`,
		restoredETag,
		http.StatusConflict,
	)

	archived = admin.call(
		t,
		http.MethodPost,
		path+"/archive",
		`{}`,
		restoredETag,
		http.StatusOK,
	)
	archiveETag = archived.Header().Get(httplib.HeaderETag)

	session := admin

	session.actor.Method = audit.MethodSession
	session.actor.CSRFToken = "test-csrf"
	session.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":false}`,
		archiveETag,
		http.StatusForbidden,
	)
	admin.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":false}`,
		"",
		http.StatusPreconditionRequired,
	)
	admin.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":false}`,
		restoredETag,
		http.StatusConflict,
	)

	admin.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":false}`,
		archiveETag,
		http.StatusUnprocessableEntity,
	)
	admin.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":true}`,
		restoredETag,
		http.StatusConflict,
	)

	deleted := admin.call(
		t,
		http.MethodDelete,
		path,
		`{"confirm":true}`,
		archiveETag,
		http.StatusNoContent,
	)
	require.NotEmpty(t, deleted.Header().Get(httplib.XSchedulerDesiredRevision))
	require.NotEmpty(t, deleted.Header().Get(httplib.XSchedulerAppliedRevision))
	require.Empty(t, deleted.Body.String())
}

func TestPostgresReportProjectionByGrant(t *testing.T) {
	t.Parallel()

	owner := newReportWriteFixture(t)
	created := owner.call(
		t,
		http.MethodPost,
		reportWritePath,
		reportWriteBody,
		"",
		http.StatusCreated,
	)
	path := created.Header().Get(httplib.Location)
	etag := created.Header().Get(httplib.HeaderETag)
	other := owner

	other.actor.AccountID = uuid.New()

	_, err := owner.pool.Exec(
		t.Context(),
		"insert into accounts(id,login,role,source) values ($1,'other','editor','local')",
		other.actor.AccountID,
	)
	require.NoError(t, err)

	for _, method := range []audit.Method{audit.MethodSession, audit.MethodToken} {
		other.actor.Method = method

		set := func(mask int) {
			t.Helper()

			_, err := owner.pool.Exec(
				t.Context(),
				"update reports set active=true,everyone_mask=$1",
				mask,
			)
			require.NoError(t, err)
		}
		set(4)

		viewer := other

		viewer.actor.Role = auth.RoleViewer

		for _, path := range []string{path + "/access", path + "/links"} {
			viewer.call(t, http.MethodGet, path, "", "", http.StatusNotFound)
		}

		if method == audit.MethodToken {
			other.call(
				t,
				http.MethodPost,
				path+"/links",
				`{"confirm":true,"expires_at":null}`,
				"",
				http.StatusNotFound,
			)
		}

		hidden := other.call(
			t,
			http.MethodGet,
			path,
			"",
			"",
			http.StatusNotFound,
		)
		require.Empty(t, hidden.Header().Get(httplib.HeaderETag))
		other.call(
			t,
			http.MethodGet,
			path+"/versions",
			"",
			"",
			http.StatusNotFound,
		)

		page := other.call(
			t,
			http.MethodGet,
			reportWritePath,
			"",
			"",
			http.StatusOK,
		)
		require.JSONEq(t, `{"items":[],"total":0}`, page.Body.String())

		for _, mask := range []int{1, 2, 3, 6} {
			set(mask)

			detail := other.call(t, http.MethodGet, path, "", "", http.StatusOK)
			require.Empty(t, detail.Header().Get(httplib.HeaderETag))
			require.NotContains(t, detail.Body.String(), `"dsl"`)
			require.Contains(
				t,
				detail.Body.String(),
				fmt.Sprintf(
					`"view":%t,"use":%t,"edit":false,"manage":false`,
					mask&1 != 0,
					mask&2 != 0,
				),
			)
			other.call(
				t,
				http.MethodGet,
				path+"/versions",
				"",
				"",
				http.StatusForbidden,
			)
			other.call(
				t,
				http.MethodGet,
				path+"/access",
				"",
				"",
				http.StatusForbidden,
			)
		}

		set(5)

		full := other.call(t, http.MethodGet, path, "", "", http.StatusOK)
		require.Equal(t, etag, full.Header().Get(httplib.HeaderETag))
		require.Contains(t, full.Body.String(), `"dsl"`)
		other.call(t, http.MethodGet, path+"/versions", "", "", http.StatusOK)
		other.call(
			t,
			http.MethodGet,
			path+"/access",
			"",
			"",
			http.StatusForbidden,
		)
		other.call(
			t,
			http.MethodGet,
			path+"/links",
			"",
			"",
			http.StatusForbidden,
		)
	}
}
