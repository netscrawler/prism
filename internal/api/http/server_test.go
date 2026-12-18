package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/service"
	"support_bot/internal/web"
)

// notFoundProvider возвращает отсутствие отчёта в тестах сервера.
type notFoundProvider struct{}

// GenerateReport возвращает результат генерации отчёта.
func (notFoundProvider) GenerateReport(
	context.Context,
	[32]byte,
	func() error,
) (service.PublicReport, error) {
	return service.PublicReport{}, models.ErrNotFound
}

// serve отправляет тестовый запрос в HTTP-сервер.
func serve(
	t *testing.T,
	enabled bool,
	method, target string,
) *httptest.ResponseRecorder {
	t.Helper()

	log := slog.New(slog.DiscardHandler)
	s := New(
		&Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: enabled},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)
	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(
		rec,
		httptest.NewRequest(method, target, http.NoBody),
	)

	return rec
}

// TestServer_NotFoundJSON проверяет JSON-ответ для неизвестного HTTP-маршрута.
func TestServer_NotFoundJSON(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// enabled — включён ли проверяемый режим.
		enabled bool
		// method — HTTP-метод запроса.
		method string
		// target — путь тестового HTTP-запроса.
		target string
		// noStore — ожидается ли заголовок запрета кэширования.
		noStore bool
	}{
		{"auth disabled", false, http.MethodGet, "/api/v1/auth/me", true},
		{"reports disabled", false, http.MethodGet, "/api/v1/reports", true},
		{
			"public still routed",
			false,
			http.MethodGet,
			"/api/v1/public/report/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
			true,
		},
		{"unknown resource", true, http.MethodGet, "/api/v1/nope", true},
		{"removed route", true, http.MethodGet, "/api/v1/lk/reports", true},
		{"login disabled", false, http.MethodPost, "/api/v1/auth/login", true},
		{"auth enabled post", true, http.MethodPost, "/api/v1/auth/x", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, tt.enabled, tt.method, tt.target)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d", rec.Code)
			}

			var body struct {
				// Error — сведения об ошибке HTTP-ответа.
				Error string `json:"error"`
				// RequestID — идентификатор HTTP-запроса.
				RequestID string `json:"request_id"`
			}

			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("body: %v: %q", err, rec.Body.String())
			}

			if body.Error != "not_found" {
				t.Fatalf("error = %q", body.Error)
			}

			id := rec.Header().Get("X-Request-ID")
			if body.RequestID == "" || body.RequestID != id {
				t.Fatalf("request_id %q != header %q", body.RequestID, id)
			}

			noStore := rec.Header().Get("Cache-Control") == "no-store"
			if noStore != tt.noStore {
				t.Fatalf("no-store = %v", noStore)
			}
		})
	}
}

// TestServer_MetricsRoutesInternal проверяет изоляцию внутренних маршрутов.
func TestServer_MetricsRoutesInternal(t *testing.T) {
	for _, path := range []string{"/metrics", "/healthz", "/readyz"} {
		rec := serve(t, true, http.MethodGet, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, rec.Code)
		}
	}
}

// TestServer_LoginRateLimited проверяет ограничение частоты запросов входа.
func TestServer_LoginRateLimited(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := New(
		&Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)

	for i := 1; i <= 21; i++ {
		req := httptest.NewRequest(
			http.MethodPost, "/api/v1/auth/login", http.NoBody,
		)

		req.RemoteAddr = "192.0.2.1:1234"

		rec := httptest.NewRecorder()
		s.srv.Handler.ServeHTTP(rec, req)

		want := http.StatusBadRequest // пустое тело: лимитер пропустил
		if i == 21 {
			want = http.StatusTooManyRequests
		}

		if rec.Code != want {
			t.Fatalf("request %d: status = %d, want %d", i, rec.Code, want)
		}
	}
}

// TestServer_LoginForeignOrigin проверяет отказ входа с чужого Origin.
func TestServer_LoginForeignOrigin(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := New(
		&Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true, PublicOrigin: "https://web.example.com/"},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)
	req := httptest.NewRequest(
		http.MethodPost, "/api/v1/auth/login", http.NoBody,
	)
	req.Header.Set("Origin", "https://evil.example")

	rec := httptest.NewRecorder()
	s.srv.Handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d", rec.Code)
	}
}

// testWeb — зависимости ЛК без БД: хватает маршрутов, не доходящих до запросов.
func testWeb(log *slog.Logger) WebDeps {
	s := auth.NewSessions(nil)

	return WebDeps{
		Auth: handlers.NewAuthHandler(
			auth.NewLogin(nil),
			s,
			nil,
			"",
			"Europe/Moscow",
			false,
			1024,
			log,
		),
		Users:  handlers.NewUsersHandler(nil, s, 1024, log),
		Audit:  handlers.NewAuditHandler(nil, 0, log),
		Groups: handlers.NewGroupsHandler(nil, 1024, log),
		Connections: handlers.NewConnectionsHandler(
			nil,
			auth.NewConnectionCheckLimiter(),
			1024,
			log,
		),
		Reports:         handlers.NewReportsHandler(nil, nil, nil, log),
		Runs:            handlers.NewRunsHandler(nil, nil, nil, log),
		EditorContracts: handlers.NewEditorContractsHandler(nil, nil, log),
		Secrets:         handlers.NewSecretsHandler(nil, nil, 1024, log),
		Scripts:         handlers.NewScriptsHandler(nil, 1024, log),
		AlertRules:      handlers.NewAlertRulesHandler(nil, 1024, log),
		Sessions:        s,
		Limiter:         auth.NewRateLimiter(20, time.Minute),
	}
}

// TestServer_MeWithoutCookie проверяет отказ запроса текущего пользователя без cookie сессии.
func TestServer_MeWithoutCookie(t *testing.T) {
	rec := serve(
		t,
		true,
		http.MethodGet,
		"/api/v1/auth/me",
	)
	if rec.Code != http.StatusUnauthorized ||
		strings.Contains(rec.Body.String(), "report_timezone") ||
		rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf(
			"status = %d cache = %q body = %s",
			rec.Code,
			rec.Header().Get("Cache-Control"),
			rec.Body,
		)
	}
}
