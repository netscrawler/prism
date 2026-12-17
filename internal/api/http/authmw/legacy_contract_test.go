package authmw

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Шаблоны ниже различают SQL-запросы чтения и продления сессий и API-токенов.
const (
	// getSessionSQL содержит SQL-шаблон чтения сессии вместе с учётной записью.
	getSessionSQL = "from sessions s join accounts a"
	// touchSessionSQL содержит SQL-шаблон обновления времени последнего использования сессии.
	touchSessionSQL = "update sessions"
	// getTokenSQL содержит SQL-шаблон чтения API-токена вместе с учётной записью.
	getTokenSQL = "from api_tokens t join accounts a"
	// rawToken содержит предъявляемый в тестах Bearer-токен.
	rawToken = "api_secret"
)

// sessionColumns перечисляет колонки тестовой записи сессии.
var sessionColumns = []string{
	"id", "account_id", "csrf_token", "created_at", "last_request_at", "login",
	"display_name", "email", "source", "role", "permissions", "disabled",
	"must_change_password", "ad_denied", "ad_checked_at", "telegram_linked",
}

// tokenColumns перечисляет колонки тестовой записи API-токена.
var tokenColumns = []string{
	"id", "account_id", "expires_at", "last_used_at", "revoked_at", "login",
	"display_name", "email", "source", "role", "permissions", "disabled",
	"must_change_password", "ad_denied", "ad_checked_at", "telegram_linked",
}

// newTransportSessions создаёт хранилище сессий с заглушкой PostgreSQL для HTTP-тестов.
func newTransportSessions(t *testing.T) (*auth.Sessions, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return auth.NewSessions(pool), pool
}

// expectSession настраивает ожидания SQL-запроса для session.
func expectSession(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	created, last time.Time,
	role string,
	disabled bool,
) {
	pool.ExpectQuery(getSessionSQL).
		WithArgs(auth.HashToken("tok")).
		WillReturnRows(
			pgxmock.NewRows(sessionColumns).AddRow(
				pgUUID(
					id,
				), pgUUID(id), "csrf", created, last, "ivanov", "Ivanov",
				"i@x", "local", role, []string{"publish_reports"}, disabled, true, false, pgtype.Timestamptz{}, false,
			),
		)
}

// expectToken настраивает ожидания SQL-запроса для token.
func expectToken(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	expires time.Time,
	last, revoked pgtype.Timestamptz,
	disabled bool,
) {
	pool.ExpectQuery(getTokenSQL).
		WithArgs(auth.HashToken(rawToken)).
		WillReturnRows(
			pgxmock.NewRows(tokenColumns).AddRow(
				pgUUID(
					id,
				), pgUUID(id), expires, last, revoked, "ivanov", "Ivanov",
				"i@x", "local", "editor", []string{"publish_reports"}, disabled, false, false, pgtype.Timestamptz{}, false,
			),
		)
}

// pgUUID преобразует UUID в валидное значение PostgreSQL для теста.
func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// pgTime преобразует время в валидное значение PostgreSQL для теста.
func pgTime(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// sessionRequest создаёт HTTP-запрос с cookie пользовательской сессии.
func sessionRequest(
	t *testing.T,
	pool pgxmock.PgxPoolIface,
	s *auth.Sessions,
	cookie string,
) (int, *auth.Principal, *audit.Actor) {
	t.Helper()

	var (
		principal *auth.Principal
		actor     *audit.Actor
	)

	h := Authenticate(s, nil, slog.New(slog.DiscardHandler))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			p, _ := auth.PrincipalFrom(r.Context())
			a, _ := audit.ActorFrom(r.Context())

			principal, actor = &p, &a
		}),
	)
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	return w.Code, principal, actor
}

// tokenRequest создаёт HTTP-запрос с Bearer-токеном.
func tokenRequest(
	t *testing.T,
	pool pgxmock.PgxPoolIface,
	s *auth.Sessions,
	authorization, cookie string,
) (*httptest.ResponseRecorder, *auth.Principal, *audit.Actor) {
	t.Helper()

	var (
		principal *auth.Principal
		actor     *audit.Actor
	)

	h := Authenticate(s, nil, slog.New(slog.DiscardHandler))(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			p, _ := auth.PrincipalFrom(r.Context())
			a, _ := audit.ActorFrom(r.Context())

			principal, actor = &p, &a
		}),
	)
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	r.Header.Set("Authorization", authorization)

	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: cookie})
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	return w, principal, actor
}

func TestLDAPCredentialFreshness(t *testing.T) {
	tests := []struct {
		name   string
		source string
		bearer bool
		want   int
	}{
		{"stale LDAP session", "ldap", false, http.StatusServiceUnavailable},
		{"stale LDAP token", "ldap", true, http.StatusServiceUnavailable},
		{"local session", "local", false, http.StatusOK},
		{"local token", "local", true, http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, pool := newTransportSessions(t)
			id := pgUUID(uuid.New())
			now := time.Now()
			accountCols := []any{
				"ivanov", "Ivanov", "i@x", tt.source, auth.RoleAdmin,
				[]string{},
				false, false,
				false, pgTime(now.Add(-24*time.Hour - time.Minute)), false,
			}

			var authorization, cookie string

			if tt.bearer {
				authorization = "Bearer " + rawToken
				pool.ExpectQuery(getTokenSQL).
					WithArgs(auth.HashToken(rawToken)).
					WillReturnRows(pgxmock.NewRows(tokenColumns).
						AddRow(append([]any{id, id, now.Add(time.Hour), pgTime(now), pgtype.Timestamptz{}}, accountCols...)...),
					)
			} else {
				cookie = "tok"
				pool.ExpectQuery(getSessionSQL).
					WithArgs(auth.HashToken(cookie)).
					WillReturnRows(pgxmock.NewRows(sessionColumns).
						AddRow(append([]any{id, id, "csrf", now, now}, accountCols...)...),
					)
			}

			rec, principal, _ := tokenRequest(t, pool, s, authorization, cookie)
			if rec.Code != tt.want {
				t.Fatalf(
					"status=%d, want %d, body=%s",
					rec.Code,
					tt.want,
					rec.Body,
				)
			}

			if tt.want == http.StatusServiceUnavailable &&
				(principal != nil || !strings.Contains(rec.Body.String(), `"ldap_unavailable"`)) {
				t.Fatalf("principal=%v, body=%s", principal, rec.Body)
			}
		})
	}
}

// TestAuthenticateSessionContract проверяет аутентификацию HTTP-запроса по cookie сессии.
func TestAuthenticateSessionContract(t *testing.T) {
	t.Run("no cookie", func(t *testing.T) {
		s, pool := newTransportSessions(t)
		if code, principal, _ := sessionRequest(
			t,
			pool,
			s,
			"",
		); code != http.StatusUnauthorized ||
			principal != nil {
			t.Fatalf("code=%d principal=%v", code, principal)
		}
	})
	t.Run("unknown cookie", func(t *testing.T) {
		s, pool := newTransportSessions(t)
		pool.ExpectQuery(getSessionSQL).
			WithArgs(auth.HashToken("tok")).
			WillReturnError(pgx.ErrNoRows)

		if code, principal, _ := sessionRequest(
			t,
			pool,
			s,
			"tok",
		); code != http.StatusUnauthorized ||
			principal != nil {
			t.Fatalf("code=%d principal=%v", code, principal)
		}
	})
	t.Run("database error", func(t *testing.T) {
		s, pool := newTransportSessions(t)
		pool.ExpectQuery(getSessionSQL).
			WithArgs(auth.HashToken("tok")).
			WillReturnError(io.ErrUnexpectedEOF)

		if code, _, _ := sessionRequest(
			t,
			pool,
			s,
			"tok",
		); code != http.StatusInternalServerError {
			t.Fatalf("code=%d", code)
		}
	})

	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// created — возраст сессии с момента создания.
		created time.Duration
		// last — время последней активности.
		last time.Duration
		// disabled — отключена ли учётная запись.
		disabled bool
		// want — ожидаемый результат сценария.
		want int
	}{
		{
			"idle expired",
			-time.Hour,
			-auth.IdleTimeout - time.Minute,
			false,
			http.StatusUnauthorized,
		},
		{"active", -time.Hour, -30 * time.Second, false, http.StatusOK},
		{
			"absolute expired",
			-auth.AbsoluteTimeout - time.Minute,
			-time.Second,
			false,
			http.StatusUnauthorized,
		},
		{"disabled", -time.Hour, -time.Second, true, http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, pool := newTransportSessions(t)
			id := uuid.New()
			now := time.Now()
			expectSession(
				pool,
				id,
				now.Add(tt.created),
				now.Add(tt.last),
				"editor",
				tt.disabled,
			)

			if tt.want == http.StatusOK && -tt.last >= time.Minute {
				pool.ExpectExec(touchSessionSQL).
					WithArgs(pgUUID(id), pgxmock.AnyArg()).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			}

			code, principal, actor := sessionRequest(t, pool, s, "tok")
			if code != tt.want {
				t.Fatalf("code=%d want=%d", code, tt.want)
			}

			if tt.want == http.StatusOK &&
				(principal == nil || actor == nil || principal.Role != auth.RoleEditor || principal.CSRFToken != "csrf" || principal.AccountID != id || !slices.Equal(principal.Permissions, []string{"publish_reports"}) || actor.ID != id || actor.Method != audit.MethodSession) {
				t.Fatalf("principal=%+v actor=%+v", principal, actor)
			}
		})
	}
}

// TestAuthenticateSessionTouchesStaleSession проверяет продление времени использования старой сессии.
func TestAuthenticateSessionTouchesStaleSession(t *testing.T) {
	for _, tt := range []struct {
		// name — название проверяемого сценария.
		name string
		// last — время последней активности.
		last time.Duration
		// touch — ожидается ли обновление времени использования токена.
		touch bool
	}{{"fresh", -30 * time.Second, false}, {"stale", -2 * time.Minute, true}} {
		t.Run(tt.name, func(t *testing.T) {
			s, pool := newTransportSessions(t)
			id := uuid.New()
			now := time.Now()
			expectSession(
				pool,
				id,
				now.Add(-time.Hour),
				now.Add(tt.last),
				auth.RoleViewer,
				false,
			)

			if tt.touch {
				pool.ExpectExec(touchSessionSQL).
					WithArgs(pgUUID(id), pgxmock.AnyArg()).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			}

			if code, _, _ := sessionRequest(
				t,
				pool,
				s,
				"tok",
			); code != http.StatusOK {
				t.Fatalf("code=%d", code)
			}
		})
	}
}

// TestAuthenticateBearerContract проверяет аутентификацию HTTP-запроса по Bearer-токену.
func TestAuthenticateBearerContract(t *testing.T) {
	t.Run("accepted and sets context", func(t *testing.T) {
		s, pool := newTransportSessions(t)
		id := uuid.New()
		now := time.Now()
		expectToken(
			pool,
			id,
			now.Add(time.Hour),
			pgTime(now.Add(-time.Second)),
			pgtype.Timestamptz{},
			false,
		)

		w, principal, actor := tokenRequest(t, pool, s, "bearer "+rawToken, "")
		if w.Code != http.StatusOK || principal == nil || actor == nil ||
			principal.Method != audit.MethodToken ||
			principal.TokenID != id ||
			principal.SessionID != uuid.Nil ||
			principal.CSRFToken != "" ||
			principal.Role != auth.RoleEditor ||
			!slices.Equal(principal.Permissions, []string{"publish_reports"}) ||
			actor.Method != audit.MethodToken ||
			actor.ID != id {
			t.Fatalf(
				"code=%d principal=%+v actor=%+v",
				w.Code,
				principal,
				actor,
			)
		}
	})

	for _, tt := range []struct {
		// name — название проверяемого сценария.
		name string
		// expires — истёк ли срок действия токена.
		expires time.Duration
		// revoked — отозван ли токен.
		revoked bool
		// disabled — отключена ли учётная запись.
		disabled bool
	}{
		{"expired", -time.Minute, false, false},
		{"revoked", time.Hour, true, false},
		{"disabled", time.Hour, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, pool := newTransportSessions(t)
			now := time.Now()
			revoked := pgtype.Timestamptz{}

			if tt.revoked {
				revoked = pgTime(now.Add(-time.Minute))
			}

			expectToken(
				pool,
				uuid.New(),
				now.Add(tt.expires),
				pgTime(now.Add(-time.Second)),
				revoked,
				tt.disabled,
			)

			if w, principal, _ := tokenRequest(
				t,
				pool,
				s,
				"Bearer "+rawToken,
				"",
			); w.Code != http.StatusUnauthorized ||
				principal != nil {
				t.Fatalf("code=%d principal=%v", w.Code, principal)
			}
		})
	}

	t.Run("unknown", func(t *testing.T) {
		s, pool := newTransportSessions(t)
		pool.ExpectQuery(getTokenSQL).
			WithArgs(auth.HashToken(rawToken)).
			WillReturnError(pgx.ErrNoRows)

		if w, _, _ := tokenRequest(
			t,
			pool,
			s,
			"Bearer "+rawToken,
			"",
		); w.Code != http.StatusUnauthorized {
			t.Fatalf("code=%d", w.Code)
		}
	})

	for _, header := range []string{"Basic xxx", "Bearer", "Bearer ", "Bearer nope"} {
		t.Run("malformed "+header, func(t *testing.T) {
			s, pool := newTransportSessions(t)
			if w, _, _ := tokenRequest(
				t,
				pool,
				s,
				header,
				"",
			); w.Code != http.StatusUnauthorized {
				t.Fatalf("code=%d", w.Code)
			}
		})
	}

	t.Run("ambiguous cookie and bearer", func(t *testing.T) {
		s, pool := newTransportSessions(t)
		w, principal, _ := tokenRequest(t, pool, s, "Bearer "+rawToken, "tok")

		if w.Code != http.StatusBadRequest || principal != nil ||
			!strings.Contains(w.Body.String(), "ambiguous_auth") {
			t.Fatalf("code=%d body=%s", w.Code, w.Body)
		}
	})
}

// TestBearerSkipsCSRF проверяет пропуск CSRF-проверки для Bearer-токена.
func TestBearerSkipsCSRF(t *testing.T) {
	s, pool := newTransportSessions(t)
	now := time.Now()
	expectToken(
		pool,
		uuid.New(),
		now.Add(time.Hour),
		pgTime(now.Add(-time.Second)),
		pgtype.Timestamptz{},
		false,
	)

	h := Authenticate(
		s,
		nil,
		slog.New(slog.DiscardHandler),
	)(
		CSRF(
			"https://web.example.com",
		)(
			http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
		),
	)
	r := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
	r.Header.Set("Authorization", "Bearer "+rawToken)

	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if w.Code != http.StatusOK {
		t.Fatalf("code=%d", w.Code)
	}
}

// TestClientIPContract проверяет выбор IP клиента с учётом доверенных прокси.
func TestClientIPContract(t *testing.T) {
	trusted, err := auth.ParseTrusted([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		// name — название проверяемого сценария.
		name string
		// remote — адрес непосредственного HTTP-клиента.
		remote string
		// forwarded — значение заголовка X-Forwarded-For.
		forwarded string
		// want — ожидаемый результат сценария.
		want string
	}{
		{"no headers", "203.0.113.5:1000", "", "203.0.113.5"},
		{"untrusted ignores xff", "203.0.113.5:1000", "6.6.6.6", "203.0.113.5"},
		{"trusted chain", "10.0.0.1:1000", "1.2.3.4, 10.0.0.2", "1.2.3.4"},
		{"spoofed left", "10.0.0.1:1000", "9.9.9.9, 1.2.3.4", "1.2.3.4"},
		{"ipv6", "10.0.0.1:1000", "2001:db8::1", "2001:db8::1"},
		{"malformed stops", "10.0.0.1:1000", "1.2.3.4, unknown, 10.0.0.2", "10.0.0.2"},
		{"all trusted", "10.0.0.1:1000", "10.0.0.9, 10.0.0.2", "10.0.0.9"},
		{"mapped remote", "[::ffff:10.0.0.1]:1234", "1.2.3.4", "1.2.3.4"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

			r.RemoteAddr = tt.remote

			if tt.forwarded != "" {
				r.Header.Set("X-Forwarded-For", tt.forwarded)
			}

			if got := ClientIP(
				r,
				trusted,
			); got != netip.MustParseAddr(
				tt.want,
			) {
				t.Fatalf("got %v want %s", got, tt.want)
			}
		})
	}

	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	r.RemoteAddr = "10.0.0.1:1000"
	r.Header.Set("Forwarded", "for=6.6.6.6")
	r.Header.Set("X-Forwarded-For", "1.2.3.4")

	if got := ClientIP(r, trusted); got != netip.MustParseAddr("1.2.3.4") {
		t.Fatalf("Forwarded must be ignored, got %v", got)
	}
}

// TestCSRFContract проверяет защиту изменяющих запросов сессионного клиента от CSRF.
func TestCSRFContract(t *testing.T) {
	// Тестовые константы ниже задают стабильные входные данные сценария.
	// origin задаёт допустимый источник запроса в тесте.
	const origin = "https://web.example.com"

	h := CSRF(
		origin + "/",
	)(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		),
	)

	for _, tt := range []struct {
		// name — название проверяемого сценария.
		name string
		// method — HTTP-метод запроса.
		method string
		// token — значение токена в запросе.
		token string
		// origin — значение заголовка Origin.
		origin string
		// want — ожидаемый результат сценария.
		want int
	}{
		{"no token", http.MethodDelete, "", "", http.StatusForbidden},
		{"wrong token", http.MethodDelete, "bad", "", http.StatusForbidden},
		{"evil origin", http.MethodDelete, "tok", "https://evil.example", http.StatusForbidden},
		{"null origin", http.MethodDelete, "tok", "null", http.StatusForbidden},
		{"valid origin", http.MethodDelete, "tok", origin, http.StatusOK},
		{"no origin", http.MethodPost, "tok", "", http.StatusOK},
		{"safe method", http.MethodGet, "", "", http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "/x", http.NoBody)

			r = r.WithContext(
				auth.WithPrincipal(
					r.Context(),
					auth.Principal{CSRFToken: "tok"},
				),
			)

			if tt.token != "" {
				r.Header.Set("X-Csrf-Token", tt.token)
			}

			if tt.origin != "" {
				r.Header.Set("Origin", tt.origin)
			}

			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)

			if w.Code != tt.want ||
				tt.want == http.StatusForbidden &&
					!strings.Contains(w.Body.String(), "csrf_failed") {
				t.Fatalf("code=%d body=%s", w.Code, w.Body)
			}
		})
	}

	t.Run("token skips csrf", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodPost, "/x", http.NoBody)

		r = r.WithContext(
			auth.WithPrincipal(
				r.Context(),
				auth.Principal{Method: audit.MethodToken},
			),
		)

		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code != http.StatusOK {
			t.Fatalf("code=%d", w.Code)
		}
	})
	t.Run("no principal", func(t *testing.T) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/x", http.NoBody))

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("code=%d", w.Code)
		}
	})
}

// TestCheckOriginContract проверяет допустимые значения заголовка Origin.
func TestCheckOriginContract(t *testing.T) {
	h := CheckOrigin(
		"https://web.example.com/",
	)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	)
	for origin, want := range map[string]int{"https://evil.example": http.StatusForbidden, "": http.StatusOK, "https://web.example.com": http.StatusOK} {
		t.Run(origin, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/x", http.NoBody)
			if origin != "" {
				r.Header.Set("Origin", origin)
			}

			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)

			if w.Code != want {
				t.Fatalf("code=%d", w.Code)
			}
		})
	}
}

// TestSessionAndPasswordChangeGatesContract проверяет ограничения сессионных маршрутов и обязательной смены пароля.
func TestSessionAndPasswordChangeGatesContract(t *testing.T) {
	next := http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
	)
	for _, pattern := range SessionOnly {
		t.Run("token cannot "+pattern, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/x", http.NoBody)

			r.Pattern = pattern
			r = r.WithContext(
				auth.WithPrincipal(
					r.Context(),
					auth.Principal{Method: audit.MethodToken},
				),
			)

			w := httptest.NewRecorder()
			RequireSession(next).ServeHTTP(w, r)

			if w.Code != http.StatusForbidden ||
				!strings.Contains(w.Body.String(), "session_required") {
				t.Fatalf("code=%d body=%s", w.Code, w.Body)
			}
		})
	}

	for _, pattern := range []string{"GET /api/v1/auth/me", "POST /api/v1/auth/password"} {
		t.Run("password change allows "+pattern, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/x", http.NoBody)

			r.Pattern = pattern
			r = r.WithContext(
				auth.WithPrincipal(
					r.Context(),
					auth.Principal{
						Method:             audit.MethodSession,
						MustChangePassword: true,
					},
				),
			)

			w := httptest.NewRecorder()
			RequirePasswordChange(next).ServeHTTP(w, r)

			if w.Code != http.StatusOK {
				t.Fatalf("code=%d", w.Code)
			}
		})
	}

	r := httptest.NewRequest(http.MethodPost, "/x", http.NoBody)

	r.Pattern = "POST /api/v1/users/{user_id}/reset-password"
	r = r.WithContext(
		auth.WithPrincipal(
			r.Context(),
			auth.Principal{MustChangePassword: true},
		),
	)

	w := httptest.NewRecorder()
	RequirePasswordChange(next).ServeHTTP(w, r)

	if w.Code != http.StatusForbidden ||
		!strings.Contains(w.Body.String(), "password_change_required") {
		t.Fatalf("code=%d body=%s", w.Code, w.Body)
	}
}

// TestRateLimitHTTPContract проверяет HTTP-ответ при превышении лимита запросов.
func TestRateLimitHTTPContract(t *testing.T) {
	h := Middleware(
		auth.NewRateLimiter(1, time.Minute),
		nil,
	)(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		),
	)
	for range 2 {
		r := httptest.NewRequest(http.MethodPost, "/login", http.NoBody)

		r.RemoteAddr = "203.0.113.5:1000"

		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code == http.StatusTooManyRequests {
			if w.Header().Get("Retry-After") == "" ||
				!strings.Contains(w.Body.String(), "rate_limited") {
				t.Fatalf("headers=%v body=%s", w.Header(), w.Body)
			}
		}
	}
}
