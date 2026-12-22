package tests

import (
	"net/http"
	"strings"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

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

	editor.call(
		t,
		http.MethodPut,
		path+"/access",
		`{"all":true,"groups":[]}`,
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
		"update reports set all_access = true where id = $1",
		reportID,
	)
	require.NoError(t, err)

	access := editor.call(
		t,
		http.MethodPut,
		path+"/access",
		`{"all":false,"groups":[]}`,
		etag,
		http.StatusOK,
	)
	require.Contains(t, access.Body.String(), `"version":1`)
	require.Contains(t, access.Body.String(), `"scheduler":`)
	require.NotEqual(t, etag, access.Header().Get(httplib.HeaderETag))

	var all bool

	require.NoError(t, editor.pool.QueryRow(
		t.Context(), "select all_access from reports where id = $1", reportID,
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
