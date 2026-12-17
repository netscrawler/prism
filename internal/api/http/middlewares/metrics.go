package middlewares

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"support_bot/internal/metrics"
)

// Metrics считает HTTP-запросы и измеряет их длительность по шаблону маршрута.
func (mw *MW) Metrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		route := r.Pattern
		_, path, hasMethod := strings.Cut(route, " ")

		if !hasMethod {
			path = route
		}

		isProtected := isProtectedAPIPath(path)
		if isProtected {
			route = path
		}

		rec := &responseRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
			trackFile:      isProtected,
		}

		next.ServeHTTP(rec, r)

		end := rec.fileStarted
		if end.IsZero() {
			end = time.Now()
		}

		metrics.HTTPRequests.WithLabelValues(route, strconv.Itoa(rec.status)).
			Inc()
		metrics.HTTPRequestDuration.WithLabelValues(route).
			Observe(end.Sub(start).Seconds())
	})
}
