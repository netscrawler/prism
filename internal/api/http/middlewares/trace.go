package middlewares

import (
	"log/slog"
	"net/http"

	"prism/internal/pkg/logger"

	"github.com/google/uuid"
)

// Константы задают ограничения и имена, используемые HTTP-обработчиками.
const (
	// TraceIDKey задаёт ключ идентификатора трассировки в журнале.
	TraceIDKey = "trace_id"
)

// Trace добавляет идентификатор трассировки в контекст запроса.
func (mw *MW) Trace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trace := uuid.New().String()

		ctx := logger.AppendCtx(r.Context(), slog.String(TraceIDKey, trace))

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
