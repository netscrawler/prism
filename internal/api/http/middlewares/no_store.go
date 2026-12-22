package middlewares

import (
	"net/http"

	"prism/internal/pkg/httplib"
)

// NoStore запрещает кэшировать ответ обработчика.
func (mw *MW) NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(httplib.CacheControl, "no-store")

		next.ServeHTTP(w, r)
	})
}
