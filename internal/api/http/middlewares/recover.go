package middlewares

import (
	"net/http"
	"strings"

	"support_bot/internal/pkg/httplib"
)

// RecoverMiddleware преобразует панику обработчика в ответ об ошибке сервера.
func (mw *MW) RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				// Логируем только метод и путь: r целиком содержит заголовки
				// (Authorization/Cookie), которые нельзя писать в лог.
				attributes := []any{
					"method", r.Method,
					"url", requestLogURL(r),
				}
				if !strings.HasPrefix(r.URL.Path, publicReportPrefix) {
					attributes = append(attributes, "error", err)
				}

				mw.log.ErrorContext(
					r.Context(),
					"panic recovered",
					attributes...)

				httplib.ErrInternal.WriteCtx(w, r)
			}
		}()

		next.ServeHTTP(w, r)
	})
}
