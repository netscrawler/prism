package middlewares

import (
	"bytes"
	"cmp"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"prism/internal/pkg/httplib"
)

const (
	publicDashboardPrefix = "/api/v1/public/dashboards/"
	publicReportPrefix    = "/api/v1/public/report/"
)

// isProtectedAPIPath выделяет запросы, которые могут содержать конфиденциальные данные.
func isProtectedAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/v1/") &&
		!strings.HasPrefix(path, "/api/v1/public/") &&
		path != "/api/v1/openapi.yaml"
}

// hasNoBodyLog определяет маршруты, тело которых нельзя записывать в журнал.
func hasNoBodyLog(path string) bool {
	return isProtectedAPIPath(path) ||
		strings.HasPrefix(path, publicReportPrefix) ||
		strings.HasPrefix(path, publicDashboardPrefix)
}

func requestLogURL(r *http.Request) string {
	if strings.HasPrefix(r.URL.Path, publicDashboardPrefix) {
		return publicDashboardPrefix + "{token}"
	}

	if strings.HasPrefix(r.URL.Path, publicReportPrefix) {
		return publicReportPrefix + "{token}"
	}

	if hasNoBodyLog(r.URL.Path) {
		return cmp.Or(r.Pattern, r.URL.EscapedPath())
	}

	return r.URL.String()
}

// responseRecorder запоминает статус и размер HTTP-ответа для журнала.
type responseRecorder struct {
	http.ResponseWriter

	// status HTTP-статус ответа.
	status int
	// bodySize учитывает размер буферов, переданных в Write, до maxBodySize.
	bodySize int64
	// maxBodySize ограничивает только значение в журнале.
	maxBodySize int64
	// trackFile включает замер времени до передачи файла.
	trackFile bool
	// fileStarted хранит момент записи заголовков файла или начала записи тела.
	fileStarted time.Time
}

// WriteHeader записывает HTTP-статус и сохраняет его для журнала.
func (r *responseRecorder) WriteHeader(status int) {
	r.status = status
	if status >= 200 {
		r.markFileStart()
	}

	r.ResponseWriter.WriteHeader(status)
}

// Write учитывает размер до передачи данных, в том числе при неполной записи.
func (r *responseRecorder) Write(b []byte) (int, error) {
	r.markFileStart()

	if remaining := r.maxBodySize - r.bodySize; remaining > 0 {
		r.bodySize += min(remaining, int64(len(b)))
	}

	return r.ResponseWriter.Write(b)
}

func (r *responseRecorder) markFileStart() {
	if r.trackFile && r.fileStarted.IsZero() &&
		r.Header().Get(httplib.ContentDisposition) != "" {
		r.fileStarted = time.Now()
	}
}

// LogRequest записывает итог HTTP-запроса.
func (mw *MW) LogRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		logURL := requestLogURL(r)

		var loggedBody []byte

		if r.Body != nil && !hasNoBodyLog(r.URL.Path) {
			limited := io.LimitReader(r.Body, mw.maxBodySize)

			buf, err := io.ReadAll(limited)
			if err != nil {
				mw.log.ErrorContext(
					r.Context(),
					"Failed to read request body",
					slog.String("error", err.Error()),
				)
			}

			loggedBody = buf

			r.Body = struct {
				// Reader — источник содержимого тела HTTP-запроса.
				io.Reader
				// Closer — закрытие исходного тела HTTP-запроса.
				io.Closer
			}{
				Reader: io.MultiReader(bytes.NewReader(buf), r.Body),
				Closer: r.Body,
			}
		}

		mw.log.InfoContext(r.Context(), "Incoming request",
			slog.String("method", r.Method),
			slog.String("url", logURL),
			slog.String("remote_addr", r.RemoteAddr),
			slog.String("body", string(loggedBody)),
		)

		rec := &responseRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
			maxBodySize:    mw.maxBodySize,
		}
		next.ServeHTTP(rec, r)

		stop := time.Now()
		mw.log.InfoContext(r.Context(), "Request completed",
			slog.String("method", r.Method),
			slog.String("url", logURL),
			slog.String("remote_addr", r.RemoteAddr),
			slog.Int("status", rec.status),
			slog.Int64("response_body_size", rec.bodySize),
			slog.Duration("duration", stop.Sub(start)),
		)
	})
}
