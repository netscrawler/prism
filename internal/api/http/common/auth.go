package common

import (
	"context"
	"crypto/subtle"
	"net/http"
	"net/netip"
	"strings"

	httperrors "prism/internal/api/http/errors"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

var (
	// ErrCSRF — ошибка проверки CSRF-токена.
	ErrCSRF = httperrors.CSRF()
	// ErrSessionRequired — ошибка отсутствия необходимой сессии.
	ErrSessionRequired = httperrors.SessionRequired()
	// ErrPasswordChangeRequired — ошибка обязательной смены пароля перед действием.
	ErrPasswordChangeRequired = httperrors.PasswordChangeRequired()
	// ErrPermissionDenied — ошибка недостаточных прав для действия.
	ErrPermissionDenied = httperrors.PermissionDenied()
)

// WithSession добавляет сведения об аутентифицированном пользователе в контекст запроса.
func WithSession(
	r *http.Request,
	p auth.Principal,
	trusted []netip.Prefix,
) context.Context {
	return audit.WithActor(auth.WithPrincipal(r.Context(), p), audit.Actor{
		ID:     p.AccountID,
		Login:  p.Login,
		IP:     httplib.ClientIP(r, trusted),
		Method: p.Method,
	})
}

// OriginAllowed проверяет источник HTTP-запроса.
func OriginAllowed(r *http.Request, publicOrigin string) bool {
	o := r.Header.Get(httplib.Origin)

	return o == "" || o == strings.TrimSuffix(publicOrigin, "/")
}

// CheckCSRF проверяет защиту от подделки запроса для сессии.
func CheckCSRF(r *http.Request, p auth.Principal, publicOrigin string) bool {
	if p.Method == audit.MethodToken {
		return true
	}

	token := r.Header.Get(httplib.XCSRFToken)

	return token != "" && OriginAllowed(r, publicOrigin) &&
		subtle.ConstantTimeCompare([]byte(token), []byte(p.CSRFToken)) == 1
}
