package http

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/api/http/dto"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/testpostgres"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// authClient хранит данные для запроса по сессии или API-токену.
type authClient struct {
	cookie *http.Cookie
	csrf   string
	bearer string
}

// newAuthCall отправляет запросы клиентов через общий HTTP-маршрутизатор с тестовой БД.
func newAuthCall(
	t *testing.T,
	pool *pgxpool.Pool,
) func(authClient, string, string, string, int) *httptest.ResponseRecorder {
	t.Helper()

	const (
		authTestOrigin = "https://cabinet.example"
		maxBody        = 1024
	)

	log := slog.New(slog.DiscardHandler)
	deps := testWeb(log)

	deps.Sessions = auth.NewSessions(pool)
	deps.Auth = handlers.NewAuthHandler(
		auth.NewLogin(pool),
		deps.Sessions,
		nil,
		authTestOrigin,
		"Europe/Moscow",
		true,
		maxBody,
		log,
	)

	router := New(
		&Config{MaxBodyBytes: maxBody},
		&web.Config{Enabled: true, PublicOrigin: authTestOrigin},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	).Router().Mux()

	return func(c authClient, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()

		req := httptest.NewRequestWithContext(
			t.Context(),
			method,
			"/api/v1/auth/"+path,
			strings.NewReader(body),
		)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", authTestOrigin)

		if c.cookie != nil {
			req.AddCookie(c.cookie)
			req.Header.Set("X-Csrf-Token", c.csrf)
		}

		if c.bearer != "" {
			req.Header.Set("Authorization", "Bearer "+c.bearer)
		}

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, status, rec.Code, path)

		return rec
	}
}

// TestPostgresSessionGroupNames сверяет членство и замену сессии во всех ответах Me.
func TestPostgresSessionGroupNames(t *testing.T) {
	t.Parallel()

	const (
		loginPath       = "login"
		mePath          = "me"
		passwordPath    = "password"
		initialPassword = "initial-test-password"
		newPassword     = "new-test-password"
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

	call := newAuthCall(t, pool)

	var client authClient

	readMe := func(rec *httptest.ResponseRecorder) dto.MeResponse {
		t.Helper()

		var me dto.MeResponse

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
		require.NotNil(t, me.CSRFToken)
		assert.NotEmpty(t, *me.CSRFToken)

		return me
	}

	names := []string{"Alpha", "Zeta"}
	rec := call(
		client,
		http.MethodPost,
		loginPath,
		`{"login":"initial-admin","password":"`+initialPassword+`"}`,
		http.StatusOK,
	)
	me := readMe(rec)
	assert.Equal(t, names, me.Groups, loginPath)
	require.Len(t, rec.Result().Cookies(), 1)

	client.cookie, client.csrf = rec.Result().Cookies()[0], *me.CSRFToken

	me = readMe(call(client, http.MethodGet, mePath, "", http.StatusOK))
	assert.Equal(t, names, me.Groups, mePath)
	assert.True(t, me.MustChangePassword)

	rec = call(
		client,
		http.MethodPost,
		passwordPath,
		`{"current_password":"`+initialPassword+`","new_password":"`+newPassword+`"}`,
		http.StatusOK,
	)
	me = readMe(rec)
	assert.Equal(t, names, me.Groups, passwordPath)
	assert.False(t, me.MustChangePassword)
	assert.NotEqual(t, *me.CSRFToken, client.csrf, "CSRF должен обновиться")
	require.Len(t, rec.Result().Cookies(), 1)

	nextCookie := rec.Result().Cookies()[0]
	assert.NotEqual(
		t,
		nextCookie.Value,
		client.cookie.Value,
		"Cookie должна обновиться",
	)
	call(client, http.MethodGet, mePath, "", http.StatusUnauthorized)

	client.cookie = nextCookie

	_, err = pool.Exec(
		ctx,
		"delete from account_groups where account_id = $1",
		id,
	)
	require.NoError(t, err)

	me = readMe(call(client, http.MethodGet, mePath, "", http.StatusOK))
	assert.Equal(t, []string{}, me.Groups)
}
