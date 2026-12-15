package middlewares

import (
	"net/http"

	"support_bot/internal/pkg/httplib"
)

// RequireRunAdmission проверяет доступность исполнителя перед приёмом запуска.
func RequireRunAdmission(ready func() bool) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ready != nil && !ready() {
				httplib.NewHTTPError(
					http.StatusServiceUnavailable,
					"executor_unavailable",
					"Report executor is unavailable",
				).WriteCtx(w, r)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
