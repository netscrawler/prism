package tests

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"testing"

	"prism/internal/api/http/common"
	"prism/internal/auth"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresExplorationSessions(t *testing.T) {
	t.Parallel()

	const path = "/api/v1/exploration-sessions"

	pool := testpostgres.NewPool(t, testMigrations)
	call := newAuthCall(t, pool)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	account, _ := fixture.account(t, auth.RoleViewer)
	_, otherToken := fixture.account(t, auth.RoleAdmin)
	other := authClient{bearer: otherToken}
	login := func() authClient {
		t.Helper()

		token, csrf, err := fixture.sessions.Create(
			t.Context(),
			auth.Account{ID: account},
			"",
			netip.Addr{},
			"",
		)
		require.NoError(t, err)

		return authClient{
			cookie: common.SessionCookie(token, false),
			csrf:   csrf,
		}
	}
	owner := login()

	call(authClient{}, http.MethodPost, path, "", http.StatusUnauthorized)
	call(owner, http.MethodPost, path+"?owner=x", "", http.StatusBadRequest)

	invalid := call(owner, http.MethodPost, path, "{}", http.StatusBadRequest)
	validateOpenAPIResponse(t, "POST "+path, invalid)

	created := call(owner, http.MethodPost, path, "", http.StatusCreated)
	validateOpenAPIResponse(t, "POST "+path, created)

	var result map[string]uuid.UUID

	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &result))
	require.Len(t, result, 1)
	require.NotEqual(t, uuid.Nil, result["id"])

	item := path + "/" + result["id"].String()
	export := item + "/resume?export=true"
	call(other, http.MethodPost, export, "", http.StatusNotFound)

	for _, invalid := range []string{
		"export=yes", "export=true&export=false", "export=true&other=x",
		"export=true&exploration_id=bad", "exploration_id=" + uuid.NewString(),
	} {
		call(
			owner,
			http.MethodPost,
			item+"/resume?"+invalid,
			"",
			http.StatusBadRequest,
		)
	}

	call(owner, http.MethodPost, path+"?export=true", "", http.StatusBadRequest)
	call(
		owner,
		http.MethodDelete,
		item+"?export=true",
		"",
		http.StatusBadRequest,
	)
	call(other, http.MethodPost, item+"/resume", "", http.StatusNotFound)
	call(other, http.MethodDelete, item, "", http.StatusNotFound)
	call(owner, http.MethodPost, "logout", "", http.StatusNoContent)

	owner = login()

	resumed := call(owner, http.MethodPost, item+"/resume", "", http.StatusOK)
	validateOpenAPIResponse(t, "POST "+path+"/{session_id}/resume", resumed)
	require.JSONEq(t, created.Body.String(), resumed.Body.String())

	checked := call(owner, http.MethodPost, export, "", http.StatusOK)
	require.JSONEq(t, created.Body.String(), checked.Body.String())
	call(owner, http.MethodPost, path, "", http.StatusCreated)
	call(owner, http.MethodPost, path, "", http.StatusTooManyRequests)
	call(owner, http.MethodDelete, item, "", http.StatusNoContent)
	call(owner, http.MethodPost, item+"/resume", "", http.StatusNotFound)
	call(owner, http.MethodPost, export, "", http.StatusNotFound)
	call(owner, http.MethodDelete, item, "", http.StatusNotFound)
	call(owner, http.MethodPost, path, "", http.StatusCreated)
}
