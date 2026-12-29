package tests

import (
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

func TestPostgresExplorationLimits(t *testing.T) {
	t.Parallel()

	const (
		path    = "/api/v1/exploration-limits"
		global  = `{"query_seconds":300,"parallel_queries":2,"memory_bytes":536870912,"temp_bytes":1073741824,"file_bytes":104857600,"rows":100000,"retention_seconds":86400,"sessions":2}`
		initial = `{"global":` + global + `,"groups":[],"users":[]}`
	)

	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	_, token := fixture.account(t, auth.RoleAdmin)
	admin := authClient{bearer: token}
	get := call(admin, http.MethodGet, path, "", http.StatusOK)
	validateOpenAPIResponse(t, "GET "+path, get)
	require.JSONEq(t, initial, get.Body.String())
	call(admin, http.MethodPut, path, "{", http.StatusBadRequest)
	call(admin, http.MethodPut, path, initial, http.StatusPreconditionRequired)
	call(admin, http.MethodGet, path+"?foo=bar", "", http.StatusBadRequest)

	admin.etag = get.Header().Get(httplib.HeaderETag)
	require.NotEmpty(t, admin.etag)

	for _, role := range []string{auth.RoleViewer, auth.RoleEditor} {
		_, bearer := fixture.account(t, role)
		other := authClient{bearer: bearer, etag: admin.etag}
		call(other, http.MethodGet, path, "", http.StatusForbidden)
		call(other, http.MethodPut, path, initial, http.StatusForbidden)
	}

	group := uuid.New()
	_, err := pool.Exec(
		t.Context(),
		`insert into access_groups(id,name,name_norm) values ($1,'Sales','sales')`,
		group,
	)
	require.NoError(t, err)

	user, _ := fixture.account(t, auth.RoleViewer)
	groupLimit := fmt.Sprintf(`{"id":%q,"limits":{"rows":500}}`, group)
	userLimit := fmt.Sprintf(`{"id":%q,"limits":{"sessions":4}}`, user)
	modified := strings.Replace(
		global,
		`"query_seconds":300`,
		`"query_seconds":60`,
		1,
	)
	document := fmt.Sprintf(
		`{"global":%s,"groups":[%s],"users":[%s]}`,
		modified,
		groupLimit,
		userLimit,
	)
	call(
		admin,
		http.MethodPut,
		path,
		strings.Replace(document, "groups", "typo", 1),
		http.StatusBadRequest,
	)

	replace := func(from, to string) string { return strings.Replace(document, from, to, 1) }

	for _, invalid := range []string{
		replace("sessions", "typo"),
		replace(`"query_seconds":60,`, ""),
		replace(`"groups":[`+groupLimit+"],", ""),
		replace(`"sessions":4`, `"sessions":0`),
		replace(`"rows":500`, `"rows":500,"sessions":null`),
		replace(`"rows":500`, ""),
		replace(`"temp_bytes":1073741824`, `"temp_bytes":9007199254740992`),
		replace(`"sessions":4`, `"sessions":2147483648`),
		replace(groupLimit, groupLimit+","+groupLimit),
		replace(userLimit, userLimit+","+userLimit),
		replace(group.String(), "x"+group.String()+"y"),
		replace(group.String(), uuid.NewString()),
		replace(user.String(), uuid.NewString()),
	} {
		call(
			admin,
			http.MethodPut,
			path,
			invalid,
			http.StatusUnprocessableEntity,
		)
	}

	saved := call(admin, http.MethodPut, path, document, http.StatusOK)
	validateOpenAPIResponse(t, "PUT "+path, saved)
	require.JSONEq(t, document, saved.Body.String())

	reload := call(admin, http.MethodGet, path, "", http.StatusOK)
	require.JSONEq(t, document, reload.Body.String())
	require.Equal(
		t,
		saved.Header().Get(httplib.HeaderETag),
		reload.Header().Get(httplib.HeaderETag),
	)
	call(admin, http.MethodPut, path, initial, http.StatusConflict)
	call(admin, http.MethodPut, path, `{}`, http.StatusConflict)

	admin.etag = saved.Header().Get(httplib.HeaderETag)

	groupPath := "/api/v1/groups/" + group.String()
	impact := func() authClient {
		t.Helper()

		rec := call(
			admin,
			http.MethodGet,
			groupPath+"/removal-impact",
			"",
			http.StatusOK,
		)
		require.Contains(t, rec.Body.String(), `"kind":"exploration_limits"`)

		return authClient{
			bearer: token,
			etag:   rec.Header().Get(httplib.HeaderETag),
		}
	}
	stale := impact()
	updated := call(
		admin,
		http.MethodPut,
		path,
		replace(`"rows":500`, `"rows":600`),
		http.StatusOK,
	)

	admin.etag = updated.Header().Get(httplib.HeaderETag)

	call(stale, http.MethodDelete, groupPath, "", http.StatusConflict)
	call(impact(), http.MethodDelete, groupPath, "", http.StatusNoContent)

	remaining := call(admin, http.MethodGet, path, "", http.StatusOK)
	require.JSONEq(t, replace(groupLimit, ""), remaining.Body.String())
	call(admin, http.MethodPut, path, initial, http.StatusConflict)

	admin.etag = remaining.Header().Get(httplib.HeaderETag)
	call(admin, http.MethodPut, path, initial, http.StatusOK)
	require.JSONEq(
		t,
		initial,
		call(admin, http.MethodGet, path, "", http.StatusOK).Body.String(),
	)

	var writes int

	require.NoError(
		t,
		pool.QueryRow(t.Context(), `select count(*) from audit_events where action='exploration_limits.update'`).
			Scan(&writes),
	)
	require.Equal(t, 3, writes)
}
