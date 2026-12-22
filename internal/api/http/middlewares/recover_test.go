package middlewares

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"prism/internal/pkg/httplib"
)

// TestMW_RecoverMiddleware_ReturnsInternalServerErrorAndDoesNotLogHeaders проверяет ответ 500 и отсутствие заголовков в журнале после паники.
func TestMW_RecoverMiddleware_ReturnsInternalServerErrorAndDoesNotLogHeaders(
	t *testing.T,
) {
	// Проверяем: паника в обработчике перехватывается, отдаётся 500,
	// а в лог не попадают заголовки запроса (Authorization и т.п.).
	var logBuf bytes.Buffer

	mw := NewMiddleware(slog.New(slog.NewTextHandler(&logBuf, nil)), 1024)

	handler := mw.RecoverMiddleware(
		http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
			panic("boom")
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/report", http.NoBody)
	req.Header.Set(httplib.Authorization, "Bearer secret-token")

	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf(
			"got status %d, want %d",
			rec.Code,
			http.StatusInternalServerError,
		)
	}

	if strings.Contains(logBuf.String(), "secret-token") {
		t.Fatalf(
			"log output leaked Authorization header value: %s",
			logBuf.String(),
		)
	}
}

func TestPublicReportTokenIsMaskedWithoutRoutePattern(t *testing.T) {
	const token = "private-url-token"

	var logs bytes.Buffer

	mw := NewMiddleware(slog.New(slog.NewTextHandler(&logs, nil)), 1024)
	handler := mw.RecoverMiddleware(
		mw.LogRequest(
			http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
				panic(token)
			}),
		),
	)

	req := httptest.NewRequest(
		http.MethodGet,
		publicReportPrefix+token+"?token="+token,
		http.NoBody,
	)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if strings.Contains(logs.String(), token) ||
		strings.Count(logs.String(), publicReportPrefix+"{token}") != 2 {
		t.Fatal("public request or panic logs were not masked")
	}
}
