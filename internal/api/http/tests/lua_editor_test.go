package tests

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/stretchr/testify/require"
)

const (
	luaEditorPath = "/api/v1/editor/lua"
)

func TestLuaEditor(t *testing.T) {
	t.Parallel()

	const body = `{"code":"return string.up","cursor":16}`

	f := newScriptHTTPFixture(t)
	id, token := f.account(t, auth.RoleEditor)
	call := func(input string, status int) string {
		t.Helper()

		rec := f.call(
			t,
			token,
			http.MethodPost,
			luaEditorPath,
			input,
			"",
			status,
		)
		validateOpenAPIResponse(t, "POST "+luaEditorPath, rec)
		require.Equal(t, "no-store", rec.Header().Get(httplib.CacheControl))
		require.NotContains(t, rec.Body.String(), "private_lua")

		return rec.Body.String()
	}

	require.Contains(t, call(body, http.StatusOK), `"insert":"upper"`)
	require.Contains(
		t,
		call(`{"code":"return 1","format":true}`, http.StatusOK),
		`"formatted":"return 1"`,
	)

	invalid := call(
		`{"code":"local 'private_lua'","format":true}`,
		http.StatusOK,
	)
	require.Contains(t, invalid, `"line":1`)
	require.NotContains(t, invalid, "formatted")
	call(`{"private_lua":true}`, http.StatusBadRequest)
	call(`{}`, http.StatusUnprocessableEntity)
	call(`{"code":"💡","cursor":1}`, http.StatusUnprocessableEntity)
	call(strings.Repeat("x", 1025), http.StatusRequestEntityTooLarge)

	_, err := f.pool.Exec(
		t.Context(),
		"update accounts set role='viewer' where id=$1",
		id,
	)
	require.NoError(t, err)
	call("invalid", http.StatusForbidden)
	f.call(
		t,
		"",
		http.MethodPost,
		luaEditorPath,
		body,
		"",
		http.StatusUnauthorized,
	)
}

func TestLuaEditorCSRF(t *testing.T) {
	t.Parallel()

	f := newScriptHTTPFixture(t)
	id, _ := f.account(t, auth.RoleAdmin)
	session, csrf, err := f.sessions.Create(
		t.Context(),
		auth.Account{ID: id},
		"",
		netip.Addr{},
		"",
	)
	require.NoError(t, err)

	for path, body := range map[string]string{
		luaEditorPath: `{"code":""}`,
		luaTrialPath:  `{"code":"return {}","inputs":{},"params":{}}`,
	} {
		for token, status := range map[string]int{"": http.StatusForbidden, csrf: http.StatusOK} {
			req := httptest.NewRequest(
				http.MethodPost,
				path,
				strings.NewReader(body),
			)
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: session})
			req.Header.Set(httplib.ContentType, "application/json")
			req.Header.Set(httplib.Origin, scriptOrigin)
			req.Header.Set(httplib.XCSRFToken, token)

			rec := httptest.NewRecorder()
			f.mux.ServeHTTP(rec, req)
			require.Equal(t, status, rec.Code, rec.Body.String())
		}
	}
}

func TestLuaEditorBodyLimit(t *testing.T) {
	t.Parallel()

	handler := handlers.AnalyzeLua(10<<20, slog.New(slog.DiscardHandler))
	req := httptest.NewRequest(
		http.MethodPost,
		luaEditorPath,
		strings.NewReader(strings.Repeat("x", (256<<10)+1)),
	)
	req.Header.Set(httplib.ContentType, "application/json")

	rec := httptest.NewRecorder()
	handler(rec, req)
	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
}
