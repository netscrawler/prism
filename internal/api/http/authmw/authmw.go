// Package authmw проверяет сессии, токены и права доступа в HTTP-запросах.
package authmw

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"support_bot/internal/api/http/errors"
	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/pkg/httplib"
)

var (
	// errAmbiguousAuth — ошибка одновременного использования сессии и токена.
	errAmbiguousAuth = httperrors.AmbiguousAuth()
	// ErrCSRF — ошибка проверки CSRF-токена.
	ErrCSRF = httperrors.CSRF()
	// ErrSessionRequired — ошибка отсутствия необходимой сессии.
	ErrSessionRequired = httperrors.SessionRequired()
	// ErrPasswordChangeRequired — ошибка обязательной смены пароля перед действием.
	ErrPasswordChangeRequired = httperrors.PasswordChangeRequired()
	// ErrPermissionDenied — ошибка недостаточных прав для действия.
	ErrPermissionDenied = httperrors.PermissionDenied()
)

// SessionOnly перечисляет маршруты, доступные только по сессии.
var SessionOnly = []string{
	"POST /api/v1/auth/tokens",
	"POST /api/v1/auth/telegram-link",
	"DELETE /api/v1/auth/telegram-link",
	"GET /api/v1/auth/sessions",
	"DELETE /api/v1/auth/sessions/{session_id}",
	"POST /api/v1/auth/password",
	"POST /api/v1/lk/users/{user_id}/reset-password",
	"DELETE /api/v1/lk/users/{user_id}/sessions",
	"DELETE /api/v1/lk/users/{user_id}/telegram-link",
}

// passwordChangeAllowed перечисляет маршруты, разрешённые до обязательной смены пароля.
var passwordChangeAllowed = []string{
	"GET /api/v1/auth/me",
	"POST /api/v1/auth/password",
}

// WithSession проверяет сессионную cookie и добавляет пользователя в контекст.
func WithSession(
	r *http.Request,
	p auth.Principal,
	trusted []netip.Prefix,
) context.Context {
	return audit.WithActor(auth.WithPrincipal(r.Context(), p), audit.Actor{
		ID:     p.AccountID,
		Login:  p.Login,
		IP:     ClientIP(r, trusted),
		Method: p.Method,
	})
}

// bearerToken извлекает Bearer-токен из заголовка авторизации.
func bearerToken(h string) (string, bool) {
	scheme, tok, ok := strings.Cut(h, " ")

	return tok, ok && strings.EqualFold(scheme, "Bearer") && tok != ""
}

// Authenticate проверяет сессию или API-токен запроса.
func Authenticate(
	s *auth.Sessions,
	trusted []netip.Prefix,
	log *slog.Logger,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		next = auditTelegramLinkDenials(next, s, log)

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, err := r.Cookie(auth.CookieName)
			hasCookie := err == nil && c.Value != ""

			if h := r.Header.Get("Authorization"); h != "" {
				if hasCookie {
					errAmbiguousAuth.WriteCtx(w, r)

					return
				}

				authToken(s, w, r, h, trusted, log, next)

				return
			}

			if !hasCookie {
				httplib.ErrUnauthorized.WriteCtx(w, r)

				return
			}

			p, ok, err := s.Lookup(r.Context(), c.Value)
			if err != nil {
				if herr, mapped := httperrors.FromDomain(err); mapped {
					herr.WriteCtx(w, r)

					return
				}

				log.ErrorContext(
					r.Context(),
					"lookup session",
					slog.Any("error", err),
				)
				httplib.ErrInternal.WriteCtx(w, r)

				return
			}

			if !ok {
				httplib.ErrUnauthorized.WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r.WithContext(WithSession(r, p, trusted)))
		})
	}
}

// authToken проверяет Bearer-токен и добавляет аутентифицированного пользователя в контекст запроса.
func authToken(
	s *auth.Sessions,
	w http.ResponseWriter,
	r *http.Request,
	header string,
	trusted []netip.Prefix,
	log *slog.Logger,
	next http.Handler,
) {
	tok, ok := bearerToken(header)
	if !ok {
		httplib.ErrUnauthorized.WriteCtx(w, r)

		return
	}

	p, ok, err := s.LookupToken(r.Context(), tok)
	if err != nil {
		if herr, mapped := httperrors.FromDomain(err); mapped {
			herr.WriteCtx(w, r)

			return
		}

		log.ErrorContext(
			r.Context(),
			"lookup api token",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if !ok {
		httplib.ErrUnauthorized.WriteCtx(w, r)

		return
	}

	next.ServeHTTP(w, r.WithContext(WithSession(r, p, trusted)))
}

// originOK проверяет источник HTTP-запроса.
func originOK(r *http.Request, publicOrigin string) bool {
	o := r.Header.Get("Origin")

	return o == "" || o == strings.TrimSuffix(publicOrigin, "/")
}

// CheckOrigin отклоняет запросы с недоверенным заголовком Origin.
func CheckOrigin(publicOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !originOK(r, publicOrigin) {
				ErrCSRF.WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// CheckCSRF проверяет защиту от подделки запроса для сессии.
func CheckCSRF(r *http.Request, p auth.Principal, publicOrigin string) bool {
	if p.Method == audit.MethodToken {
		return true
	}

	token := r.Header.Get("X-Csrf-Token")

	return token != "" && originOK(r, publicOrigin) &&
		subtle.ConstantTimeCompare([]byte(token), []byte(p.CSRFToken)) == 1
}

// CSRF применяет проверку CSRF к изменяющим запросам.
func CSRF(publicOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)

				return
			}

			p, ok := auth.PrincipalFrom(r.Context())
			if !ok {
				httplib.ErrUnauthorized.WriteCtx(w, r)

				return
			}

			if !CheckCSRF(r, p, publicOrigin) {
				ErrCSRF.WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequireSession требует сессионную авторизацию.
func RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.PrincipalFrom(
			r.Context(),
		); ok && p.Method == audit.MethodToken &&
			slices.Contains(SessionOnly, r.Pattern) {
			ErrSessionRequired.WriteCtx(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// RequirePasswordChange ограничивает доступ до обязательной смены пароля.
func RequirePasswordChange(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := auth.PrincipalFrom(
			r.Context(),
		); ok && p.MustChangePassword &&
			!slices.Contains(passwordChangeAllowed, r.Pattern) {
			ErrPasswordChangeRequired.WriteCtx(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// RequirePerm требует заданное разрешение пользователя.
func RequirePerm(perm auth.Perm) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.PrincipalFrom(r.Context())
			if !ok || !auth.HasPerm(p, perm) {
				ErrPermissionDenied.WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// Middleware ограничивает частоту HTTP-запросов.
func Middleware(
	rl *auth.RateLimiter,
	trusted []netip.Prefix,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, retry := rl.Allow(ClientIP(r, trusted)); !ok {
				w.Header().
					Set("Retry-After", strconv.Itoa(int(retry.Seconds())))
				httperrors.RateLimited().WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
