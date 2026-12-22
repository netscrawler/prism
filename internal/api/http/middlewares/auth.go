package middlewares

import (
	"log/slog"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// errAmbiguousAuth — ошибка одновременного использования сессии и токена.
var errAmbiguousAuth = httperrors.AmbiguousAuth()

// SessionOnly перечисляет маршруты, доступные только по сессии.
var SessionOnly = []string{
	"POST /api/v1/auth/tokens",
	"POST /api/v1/auth/telegram-link",
	"DELETE /api/v1/auth/telegram-link",
	"GET /api/v1/auth/sessions",
	"DELETE /api/v1/auth/sessions/{session_id}",
	"POST /api/v1/auth/password",
	"POST /api/v1/users/{user_id}/reset-password",
	"DELETE /api/v1/users/{user_id}/sessions",
	"DELETE /api/v1/users/{user_id}/telegram-link",
}

// passwordChangeAllowed перечисляет маршруты, разрешённые до обязательной смены пароля.
var passwordChangeAllowed = []string{
	"GET /api/v1/auth/me",
	"POST /api/v1/auth/password",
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

			if h := r.Header.Get(httplib.Authorization); h != "" {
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

			next.ServeHTTP(w, r.WithContext(common.WithSession(r, p, trusted)))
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

	next.ServeHTTP(w, r.WithContext(common.WithSession(r, p, trusted)))
}

// CheckOrigin отклоняет запросы с недоверенным заголовком Origin.
func CheckOrigin(publicOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !common.OriginAllowed(r, publicOrigin) {
				common.ErrCSRF.WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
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

			if !common.CheckCSRF(r, p, publicOrigin) {
				common.ErrCSRF.WriteCtx(w, r)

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
			common.ErrSessionRequired.WriteCtx(w, r)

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
			common.ErrPasswordChangeRequired.WriteCtx(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// AuthMiddleware ограничивает частоту HTTP-запросов.
func AuthMiddleware(
	rl *auth.RateLimiter,
	trusted []netip.Prefix,
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, retry := rl.Allow(httplib.ClientIP(r, trusted)); !ok {
				w.Header().
					Set(httplib.RetryAfter, strconv.Itoa(int(retry.Seconds())))
				httperrors.RateLimited().WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
