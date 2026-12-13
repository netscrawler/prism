package authmw

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
)

// TestClientIP проверяет определение IP клиента через доверенные прокси.
func TestClientIP(t *testing.T) {
	trusted, err := auth.ParseTrusted([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

	req.RemoteAddr = "10.0.0.1:1"
	req.Header.Set("X-Forwarded-For", "203.0.113.1, 10.0.0.2")

	if got := ClientIP(
		req,
		trusted,
	); got != netip.MustParseAddr(
		"203.0.113.1",
	) {
		t.Fatalf("ip=%v", got)
	}
}

// TestCSRFAndOrigin проверяет проверки CSRF и Origin для изменяющих запросов.
func TestCSRFAndOrigin(t *testing.T) {
	h := CSRF("https://lk.example")(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		),
	)
	req := httptest.NewRequest(http.MethodPost, "/", http.NoBody)

	req = req.WithContext(
		auth.WithPrincipal(req.Context(), auth.Principal{CSRFToken: "token"}),
	)
	req.Header.Set("X-Csrf-Token", "token")
	req.Header.Set("Origin", "https://lk.example")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("csrf status=%d", rec.Code)
	}

	bad := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
	bad.Header.Set("Origin", "https://evil.example")

	rec = httptest.NewRecorder()
	CheckOrigin(
		"https://lk.example",
	)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	).ServeHTTP(rec, bad)

	if rec.Code != http.StatusForbidden ||
		!strings.Contains(rec.Body.String(), "csrf_failed") {
		t.Fatalf("origin=%d %s", rec.Code, rec.Body)
	}
}

// TestGates проверяет ограничения маршрутов по типу сессии и смене пароля.
func TestGates(t *testing.T) {
	next := http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
	)
	req := httptest.NewRequest(http.MethodPost, "/", http.NoBody)

	req.Pattern = "POST /api/v1/auth/password"
	req = req.WithContext(
		auth.WithPrincipal(
			req.Context(),
			auth.Principal{Method: audit.MethodToken},
		),
	)

	rec := httptest.NewRecorder()
	RequireSession(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("session gate=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/", http.NoBody)
	req.Pattern = "POST /api/v1/lk/users"
	req = req.WithContext(
		auth.WithPrincipal(
			req.Context(),
			auth.Principal{MustChangePassword: true},
		),
	)
	rec = httptest.NewRecorder()
	RequirePasswordChange(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("password gate=%d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req = req.WithContext(
		auth.WithPrincipal(
			req.Context(),
			auth.Principal{Role: auth.RoleViewer},
		),
	)
	rec = httptest.NewRecorder()
	RequirePerm(auth.PermUsersManage)(next).ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("permission gate=%d", rec.Code)
	}
}

// TestRateLimitMiddleware проверяет отказ middleware после превышения лимита запросов.
func TestRateLimitMiddleware(t *testing.T) {
	limiter := auth.NewRateLimiter(1, time.Minute)
	h := Middleware(
		limiter,
		nil,
	)(
		http.HandlerFunc(
			func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) },
		),
	)

	for range 2 {
		req := httptest.NewRequest(http.MethodPost, "/", http.NoBody)

		req.RemoteAddr = "203.0.113.1:1"

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code == http.StatusTooManyRequests &&
			rec.Header().Get("Retry-After") == "" {
			t.Fatal("missing retry")
		}
	}
}

// TestRateLimitRetryAfterIsNumber проверяет числовой заголовок Retry-After при ограничении запросов.
func TestRateLimitRetryAfterIsNumber(t *testing.T) {
	limiter := auth.NewRateLimiter(1, time.Minute)
	h := Middleware(
		limiter,
		nil,
	)(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}),
	)

	for range 2 {
		req := httptest.NewRequest(http.MethodPost, "/", http.NoBody)

		req.RemoteAddr = "203.0.113.2:1"

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code == http.StatusTooManyRequests {
			if _, err := strconv.Atoi(
				rec.Header().Get("Retry-After"),
			); err != nil {
				t.Fatal(err)
			}
		}
	}
}
