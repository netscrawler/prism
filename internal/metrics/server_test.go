package metrics

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// get выполняет запрос через реальный маршрутизатор сервера метрик.
func get(
	t *testing.T,
	ping func(context.Context) error,
	path string,
) (int, string) {
	t.Helper()

	rec := httptest.NewRecorder()
	handler := NewServer("", ping, slog.Default()).srv.Handler
	handler.ServeHTTP(
		rec,
		httptest.NewRequest(http.MethodGet, path, http.NoBody),
	)

	return rec.Code, rec.Body.String()
}

// TestHealthzOK проверяет успешный ответ проверки состояния.
func TestHealthzOK(t *testing.T) {
	code, body := get(t, func(context.Context) error {
		t.Fatal("liveness called readiness check")

		return nil
	}, "/healthz")
	if code != 200 || body != "ok" {
		t.Fatalf("got %d %q", code, body)
	}
}

// TestReadyzOK проверяет успешный ответ проверки готовности.
func TestReadyzOK(t *testing.T) {
	code, body := get(t, func(context.Context) error { return nil }, "/readyz")
	if code != http.StatusOK || body != "ok" {
		t.Fatalf("got %d %q", code, body)
	}
}

// TestReadyzError проверяет безопасный ответ при ошибке проверки готовности.
func TestReadyzError(t *testing.T) {
	code, body := get(
		t,
		func(context.Context) error {
			return errors.New("postgres://user:password@db.internal/db")
		},
		"/readyz",
	)
	if code != http.StatusServiceUnavailable || body != "not ready\n" {
		t.Fatalf("got %d %q", code, body)
	}
}

// TestReadyzTimeout проверяет ограничение времени проверки готовности.
func TestReadyzTimeout(t *testing.T) {
	start := time.Now()
	code, _ := get(t, func(ctx context.Context) error {
		<-ctx.Done()

		return ctx.Err()
	}, "/readyz")

	if code != 503 {
		t.Fatalf("got %d", code)
	}

	if d := time.Since(start); d < 1900*time.Millisecond || d > 3*time.Second {
		t.Fatalf("took %s", d)
	}
}

// TestMetricsBuildInfo проверяет публикацию версии и коммита сборки в метрике.
func TestMetricsBuildInfo(t *testing.T) {
	BuildInfo.WithLabelValues("test", "test").Set(1)

	code, body := get(t, func(context.Context) error { return nil }, "/metrics")
	if code != 200 || !strings.Contains(body, "prism_build_info") {
		t.Fatalf("got %d, no prism_build_info", code)
	}
}
