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

		isLK := strings.HasPrefix(path, "/api/v1/lk/") ||
			strings.HasPrefix(path, "/api/v1/auth/")
		if isLK {
			route = path
		}

		rec := &responseRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
			trackFile:      isLK,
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
