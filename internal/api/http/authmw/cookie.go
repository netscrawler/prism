package authmw

import (
	"net/http"

	"prism/internal/auth"
)

// SessionCookie создаёт host-only cookie серверной сессии.
func SessionCookie(token string, secure bool) *http.Cookie {
	//nolint:gosec // Secure задаётся конфигом (false только для http в разработке)
	return &http.Cookie{
		Name: auth.CookieName, Value: token, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteLaxMode,
		MaxAge: int(auth.AbsoluteTimeout.Seconds()),
	}
}

// ClearSessionCookie создаёт cookie, удаляющую серверную сессию у клиента.
func ClearSessionCookie(secure bool) *http.Cookie {
	cookie := SessionCookie("", secure) //nolint:gosec // см. SessionCookie

	cookie.MaxAge = -1

	return cookie
}
