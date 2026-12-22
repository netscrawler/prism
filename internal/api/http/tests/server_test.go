package tests

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/web"
)

// notFoundProvider возвращает отсутствие отчёта в тестах сервера.
type notFoundProvider struct{}

// GenerateReport возвращает результат генерации отчёта.
func (notFoundProvider) GenerateReport(
	context.Context,
	[32]byte,
	service.PublicRequest,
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
	s := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: enabled},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)
	rec := httptest.NewRecorder()
	s.Router().Mux().ServeHTTP(
		rec,
		httptest.NewRequest(method, target, http.NoBody),
	)

	return rec
}

// TestServer_ErrorJSON проверяет ответы с ошибками и идентификаторами запросов.
func TestServer_ErrorJSON(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// enabled — включён ли проверяемый режим.
		enabled bool
		// method — HTTP-метод запроса.
		method string
		// target — путь тестового HTTP-запроса.
		target string
		status int
		kind   string
	}{
		{
			"public still routed",
			false,
			http.MethodGet,
			"/api/v1/public/report/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
			http.StatusNotFound,
			"not_found",
		},
		{
			"unknown resource",
			true,
			http.MethodGet,
			"/api/v1/nope",
			http.StatusNotFound,
			"not_found",
		},
		{
			"removed route",
			true,
			http.MethodGet,
			"/api/v1/lk/reports",
			http.StatusNotFound,
			"not_found",
		},
		{
			"unknown auth route",
			true,
			http.MethodPost,
			"/api/v1/auth/x",
			http.StatusNotFound,
			"not_found",
		},
		{
			"me without web flag",
			false,
			http.MethodGet,
			"/api/v1/auth/me",
			http.StatusUnauthorized,
			"unauthorized",
		},
		{
			"reports without web flag",
			false,
			http.MethodGet,
			"/api/v1/reports",
			http.StatusUnauthorized,
			"unauthorized",
		},
		{
			"login without web flag",
			false,
			http.MethodPost,
			"/api/v1/auth/login",
			http.StatusBadRequest,
			"invalid_json",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, tt.enabled, tt.method, tt.target)

			if rec.Code != tt.status {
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

			if body.Error != tt.kind {
				t.Fatalf("error = %q", body.Error)
			}

			id := rec.Header().Get(httplib.XRequestID)
			if body.RequestID == "" || body.RequestID != id {
				t.Fatalf("request_id %q != header %q", body.RequestID, id)
			}

			if cache := rec.Header().
				Get(httplib.CacheControl); cache != "no-store" {
				t.Fatalf("Cache-Control = %q", cache)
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
	s := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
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
		s.Router().Mux().ServeHTTP(rec, req)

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
	s := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true, PublicOrigin: "https://web.example.com/"},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)
	req := httptest.NewRequest(
		http.MethodPost, "/api/v1/auth/login", http.NoBody,
	)
	req.Header.Set(httplib.Origin, "https://evil.example")

	rec := httptest.NewRecorder()
	s.Router().Mux().ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d", rec.Code)
	}
}

// testWeb — зависимости ЛК без БД: хватает маршрутов, не доходящих до запросов.
func testWeb(log *slog.Logger) http2.WebDeps {
	s := auth.NewSessions(nil)

	return http2.WebDeps{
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
		EditorContracts: handlers.NewEditorContractsHandler(nil, log),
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
		rec.Header().Get(httplib.CacheControl) != "no-store" {
		t.Fatalf(
			"status = %d cache = %q body = %s",
			rec.Code,
			rec.Header().Get(httplib.CacheControl),
			rec.Body,
		)
	}
}
