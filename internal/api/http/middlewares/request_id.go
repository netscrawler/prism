package middlewares

import (
	"log/slog"
	"net/http"
	"regexp"

	"prism/internal/pkg/httplib"
	"prism/internal/pkg/logger"

	"github.com/google/uuid"
)

// Константы задают ограничения и имена, используемые HTTP-обработчиками.
const (
	// RequestIDHeader задаёт имя HTTP-заголовка с идентификатором запроса.
	RequestIDHeader = "X-Request-ID"
)

// validRequestID задаёт допустимые символы и длину идентификатора запроса.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// RequestID проверяет или создаёт идентификатор HTTP-запроса.
func (mw *MW) RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID.MatchString(id) {
			id = uuid.New().String()
		}

		ctx := httplib.WithRequestID(r.Context(), id)

		ctx = logger.AppendCtx(ctx, slog.String("request_id", id))

		w.Header().Set(RequestIDHeader, id)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
