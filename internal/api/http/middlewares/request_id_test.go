package middlewares

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/pkg/httplib"
)

// TestMW_RequestID проверяет создание и передачу идентификатора HTTP-запроса.
func TestMW_RequestID(t *testing.T) {
	long := strings.Repeat("a", 129)
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// in — входной идентификатор запроса.
		in string
		// wantKeep — следует ли сохранить входной идентификатор запроса.
		wantKeep bool
	}{
		{"valid kept", "abc-123._X", true},
		{"max length kept", strings.Repeat("a", 128), true},
		{"newline replaced", "abc\ndef", false},
		{"too long replaced", long, false},
		{"empty generated", "", false},
	}

	mw := NewMiddleware(slog.New(slog.DiscardHandler), 1024)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ctxID string

			h := mw.RequestID(
				http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					ctxID = httplib.RequestIDFrom(r.Context())
				}),
			)

			req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)

			req.Header.Set(httplib.XRequestID, tt.in)

			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			got := rec.Header().Get(httplib.XRequestID)
			if got == "" || got != ctxID {
				t.Fatalf(
					"header %q, ctx %q: must be equal and non-empty",
					got,
					ctxID,
				)
			}

			if tt.wantKeep != (got == tt.in) {
				t.Fatalf(
					"got %q for input %q, keep=%v",
					got,
					tt.in,
					tt.wantKeep,
				)
			}
		})
	}
}

// TestMW_LogRequest_SkipsBodyOnAuthPaths проверяет отсутствие тел запросов аутентификации в журнале.
func TestMW_LogRequest_SkipsBodyOnAuthPaths(t *testing.T) {
	var logBuf bytes.Buffer

	mw := NewMiddleware(slog.New(slog.NewTextHandler(&logBuf, nil)), 1024)

	var seen string

	h := mw.LogRequest(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)

			seen = string(b)
		}),
	)

	// Тестовые константы ниже задают стабильные входные данные сценария.
	// body задаёт тестовое тело ответа HTTP.
	const body = `{"password":"hunter2"}`

	for _, path := range []string{"/api/v1/auth/login", "/api/v1/reports", "/api/v1/editor/lua", "/api/v1/editor/lua/trial"} {
		logBuf.Reset()

		req := httptest.NewRequest(
			http.MethodPost,
			path+"?q=private-report",
			strings.NewReader(body),
		)
		h.ServeHTTP(httptest.NewRecorder(), req)

		if strings.Contains(logBuf.String(), "hunter2") {
			t.Fatalf("%s: body leaked into log: %s", path, logBuf.String())
		}

		if strings.Contains(logBuf.String(), "private-report") {
			t.Fatalf("%s: query leaked into log: %s", path, logBuf.String())
		}

		if seen != body {
			t.Fatalf("%s: next read %q, want %q", path, seen, body)
		}
	}
}

// TestMW_RecoverMiddleware_WritesJSONInternal проверяет JSON-ответ при панике обработчика.
func TestMW_RecoverMiddleware_WritesJSONInternal(t *testing.T) {
	var logBuf bytes.Buffer

	mw := NewMiddleware(slog.New(slog.NewTextHandler(&logBuf, nil)), 1024)

	h := mw.RequestID(mw.RecoverMiddleware(
		http.HandlerFunc(
			func(_ http.ResponseWriter, _ *http.Request) { panic("boom") },
		),
	))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/reports/private-report?q=private-query",
		http.NoBody,
	)

	req.Pattern = "GET /api/v1/reports/{id}"

	h.ServeHTTP(rec, req)

	if strings.Contains(logBuf.String(), "private-") {
		t.Fatal("request data leaked into log")
	}

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d", rec.Code)
	}

	var out struct {
		// Error — сведения об ошибке HTTP-ответа.
		Error string `json:"error"`
		// RequestID — идентификатор HTTP-запроса.
		RequestID string `json:"request_id"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	if out.Error != "internal" ||
		out.RequestID != rec.Header().Get(httplib.XRequestID) ||
		out.RequestID == "" {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

// TestMW_NoStore проверяет запрет кеширования HTTP-ответа.
func TestMW_NoStore(t *testing.T) {
	mw := NewMiddleware(slog.New(slog.DiscardHandler), 1024)
	rec := httptest.NewRecorder()

	mw.NoStore(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", http.NoBody))

	if got := rec.Header().Get(httplib.CacheControl); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
}
