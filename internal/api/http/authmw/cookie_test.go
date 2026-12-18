package authmw

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/auth"
)

// TestSessionCookie проверяет свойства сессионной cookie.
func TestSessionCookie(t *testing.T) {
	cookie := SessionCookie("tok", true)
	if cookie.Name != "prism_session" || cookie.Value != "tok" ||
		!cookie.HttpOnly || !cookie.Secure ||
		cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" ||
		cookie.Domain != "" ||
		cookie.MaxAge != int(auth.AbsoluteTimeout.Seconds()) {
		t.Fatalf("cookie = %+v", cookie)
	}

	clearCookie := ClearSessionCookie(true)
	if clearCookie.Name != cookie.Name ||
		clearCookie.MaxAge >= 0 || clearCookie.Value != "" ||
		clearCookie.Path != "/" ||
		clearCookie.SameSite != cookie.SameSite ||
		!clearCookie.Secure ||
		!clearCookie.HttpOnly {
		t.Fatalf("clear cookie = %+v", clearCookie)
	}

	if SessionCookie("tok", false).Secure || ClearSessionCookie(false).Secure {
		t.Fatal("Secure must follow the flag")
	}
}

// TestPreviousCookieIgnored проверяет повторный вход при смене имени cookie.
func TestPreviousCookieIgnored(t *testing.T) {
	sessions, _ := newTransportSessions(t)
	handler := Authenticate(sessions, nil, slog.New(slog.DiscardHandler))(
		http.NotFoundHandler(),
	)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", http.NoBody)
	req.AddCookie(&http.Cookie{Name: "sbot_session", Value: "tok"})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}
