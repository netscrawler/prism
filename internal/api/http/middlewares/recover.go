package middlewares

import (
	"net/http"

	"support_bot/internal/pkg/httplib"
)

// RecoverMiddleware преобразует панику обработчика в ответ об ошибке сервера.
func (mw *MW) RecoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				// Логируем только метод и путь: r целиком содержит заголовки
				// (Authorization/Cookie), которые нельзя писать в лог.
				mw.log.Error("panic recovered",
					"error", err,
					"method", r.Method,
					"url", requestLogURL(r),
				)

				httplib.ErrInternal.WriteCtx(w, r)
			}
		}()

		next.ServeHTTP(w, r)
	})
}
