package common

import (
	"net/http"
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
