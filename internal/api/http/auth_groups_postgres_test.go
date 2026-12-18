package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"support_bot/internal/api/http/dto"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/testpostgres"
	"support_bot/internal/web"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPostgresSessionGroupNames сверяет членство и замену сессии во всех ответах Me.
func TestPostgresSessionGroupNames(t *testing.T) {
	t.Parallel()

	const (
		origin          = "https://cabinet.example"
		loginPath       = "/api/v1/auth/login"
		mePath          = "/api/v1/auth/me"
		passwordPath    = "/api/v1/auth/password"
		initialPassword = "initial-test-password"
		newPassword     = "new-test-password"
		maxBody         = 1024
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	id := uuid.New()
	hash, err := auth.HashPassword(initialPassword)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, `
		insert into accounts (id, login, source, role, password_hash, must_change_password)
		values ($1, 'initial-admin', 'local', 'admin', $2, true)
	`, id, hash)
	require.NoError(t, err)

	for _, name := range []string{"Zeta", "Alpha", "Чужая группа"} {
		groupID := uuid.New()

		_, err = pool.Exec(ctx, `
			insert into access_groups (id, name, name_norm) values ($1, $2, $3)
		`, groupID, name, strings.ToLower(name))
		require.NoError(t, err)

		if name != "Чужая группа" {
			_, err = pool.Exec(ctx, `
				insert into account_groups (account_id, group_id) values ($1, $2)
			`, id, groupID)
			require.NoError(t, err)
		}
	}

	log := slog.New(slog.DiscardHandler)
	deps := testWeb(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.Auth = handlers.NewAuthHandler(
		auth.NewLogin(pool),
		deps.Sessions,
		nil,
		origin,
		"Europe/Moscow",
		true,
		maxBody,
		log,
	)

	router := New(
		&Config{MaxBodyBytes: maxBody},
		&web.Config{Enabled: true, PublicOrigin: origin},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	).Router().Mux()

	var (
		cookie *http.Cookie
		csrf   string
	)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			ctx,
			method,
			path,
			strings.NewReader(body),
		)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Csrf-Token", csrf)

		if cookie != nil {
			req.AddCookie(cookie)
		}

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}
	readMe := func(rec *httptest.ResponseRecorder, path string) dto.MeResponse {
		t.Helper()

		require.Equal(t, http.StatusOK, rec.Code, path)

		var me dto.MeResponse

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
		require.NotNil(t, me.CSRFToken)
		assert.NotEmpty(t, *me.CSRFToken)

		return me
	}

	names := []string{"Alpha", "Zeta"}
	rec := call(
		http.MethodPost,
		loginPath,
		`{"login":"initial-admin","password":"`+initialPassword+`"}`,
	)
	me := readMe(rec, loginPath)
	assert.Equal(t, names, me.Groups, loginPath)
	require.Len(t, rec.Result().Cookies(), 1)

	cookie, csrf = rec.Result().Cookies()[0], *me.CSRFToken

	me = readMe(call(http.MethodGet, mePath, ""), mePath)
	assert.Equal(t, names, me.Groups, mePath)
	assert.True(t, me.MustChangePassword)

	rec = call(
		http.MethodPost,
		passwordPath,
		`{"current_password":"`+initialPassword+`","new_password":"`+newPassword+`"}`,
	)
	me = readMe(rec, passwordPath)
	assert.Equal(t, names, me.Groups, passwordPath)
	assert.False(t, me.MustChangePassword)
	assert.NotEqual(t, *me.CSRFToken, csrf, "CSRF должен обновиться")
	require.Len(t, rec.Result().Cookies(), 1)

	nextCookie := rec.Result().Cookies()[0]
	assert.NotEqual(
		t,
		nextCookie.Value,
		cookie.Value,
		"Cookie должна обновиться",
	)
	require.Equal(
		t,
		http.StatusUnauthorized,
		call(http.MethodGet, mePath, "").Code,
	)

	cookie = nextCookie

	_, err = pool.Exec(
		ctx,
		"delete from account_groups where account_id = $1",
		id,
	)
	require.NoError(t, err)

	me = readMe(call(http.MethodGet, mePath, ""), mePath)
	assert.Equal(t, []string{}, me.Groups)
}
