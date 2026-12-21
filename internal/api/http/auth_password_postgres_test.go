package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestPostgresPasswordChange проверяет замену сеансов без отзыва других доступов.
func TestPostgresPasswordChange(t *testing.T) {
	t.Parallel()

	const (
		password   = "initial-test-password"
		change     = `{"current_password":"` + password + `","new_password":"changed-test-password"}`
		telegramID = 123456
	)

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	call := newAuthCall(t, pool)
	sessions := auth.NewSessions(pool)
	hash, err := auth.HashPassword(password)
	require.NoError(t, err)

	account := func(login string, telegram *int64) uuid.UUID {
		t.Helper()

		id := uuid.New()
		_, insertErr := pool.Exec(
			ctx,
			`insert into accounts(id,login,source,role,password_hash,telegram_id)
		values ($1,$2,'local','viewer',$3,$4)`,
			id,
			login,
			hash,
			telegram,
		)
		require.NoError(t, insertErr)

		return id
	}

	session := func(rec *httptest.ResponseRecorder) authClient {
		t.Helper()

		var me dto.MeResponse

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &me))
		require.NotNil(t, me.CSRFToken)
		require.Len(t, rec.Result().Cookies(), 1)

		return authClient{
			cookie: rec.Result().Cookies()[0],
			csrf:   *me.CSRFToken,
		}
	}
	login := func(name string) authClient {
		t.Helper()

		body := `{"login":"` + name + `","password":"` + password + `"}`

		return session(
			call(authClient{}, http.MethodPost, "login", body, http.StatusOK),
		)
	}

	id := account("linked", new(int64(telegramID)))
	first, second := login("linked"), login("linked")
	require.NotEqual(t, first.cookie.Value, second.cookie.Value)
	call(second, http.MethodGet, "me", "", http.StatusOK)

	rec := call(
		first,
		http.MethodPost,
		"tokens",
		`{"name":"integration"}`,
		http.StatusCreated,
	)

	var token dto.CreatedToken

	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &token))

	api := authClient{bearer: token.Value}
	call(api, http.MethodGet, "me", "", http.StatusOK)

	rec = call(first, http.MethodPost, "password", change, http.StatusOK)

	next := session(rec)

	call(first, http.MethodGet, "me", "", http.StatusUnauthorized)
	call(second, http.MethodGet, "me", "", http.StatusUnauthorized)
	call(
		authClient{cookie: next.cookie, csrf: first.csrf},
		http.MethodPost,
		"logout",
		"",
		http.StatusForbidden,
	)
	call(api, http.MethodGet, "me", "", http.StatusOK)

	principal, err := sessions.TelegramPrincipal(ctx, telegramID)
	require.NoError(t, err)
	require.Equal(t, id, principal.AccountID)
	call(next, http.MethodDelete, "tokens/"+token.ID, "", http.StatusNoContent)
	call(api, http.MethodGet, "me", "", http.StatusUnauthorized)

	for _, name := range []string{"unused", "expired"} {
		id := account(name, nil)
		user := login(name)
		rec := call(
			user,
			http.MethodPost,
			"telegram-link",
			"",
			http.StatusCreated,
		)

		var code dto.TelegramLinkCode

		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &code))
		call(user, http.MethodPost, "password", change, http.StatusOK)

		var expiry time.Time

		err := pool.QueryRow(ctx, `select expires_at from telegram_link_codes where account_id=$1`, id).
			Scan(&expiry)
		require.NoError(t, err)
		require.Equal(t, code.ExpiresAt, expiry.UTC().Format(dto.TimeLayout))

		if name == "expired" {
			_, err = pool.Exec(
				ctx,
				`update telegram_link_codes set expires_at=now() where account_id=$1`,
				id,
			)
			require.NoError(t, err)
		} else {
			require.NoError(
				t,
				sessions.ApplyTelegramLinkCode(ctx, code.Code, telegramID+1),
			)
		}

		err = sessions.ApplyTelegramLinkCode(ctx, code.Code, telegramID+2)
		require.ErrorIs(t, err, auth.ErrInvalidTelegramLinkCode)
	}
}
