package middlewares

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestLogRequestResponseSize проверяет лимит журнала при записи ответа по частям.
func TestLogRequestResponseSize(t *testing.T) {
	t.Parallel()

	for limit, want := range map[int64]string{
		-1: "0", 0: "0", 4: "4", 10: "6",
	} {
		var log bytes.Buffer

		mw := NewMiddleware(slog.New(slog.NewTextHandler(&log, nil)), limit)
		handler := mw.LogRequest(
			http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for _, chunk := range []string{"abc", "de", "f"} {
					n, err := w.Write([]byte(chunk))
					assert.NoError(t, err)
					assert.Equal(t, len(chunk), n)
				}
			}),
		)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(
			rec,
			httptest.NewRequest(http.MethodGet, "/", http.NoBody),
		)
		assert.Equal(t, "abcdef", rec.Body.String())
		assert.Contains(t, log.String(), "response_body_size="+want+" ")
		assert.NotContains(t, log.String(), "abcdef")
	}
}

type shortWriter struct{ http.ResponseWriter }

func (shortWriter) Write([]byte) (int, error) { return 1, io.ErrShortWrite }

// TestLogRequestWriteError фиксирует размер переданного буфера даже при неполной записи.
func TestLogRequestWriteError(t *testing.T) {
	t.Parallel()

	var log bytes.Buffer

	mw := NewMiddleware(slog.New(slog.NewTextHandler(&log, nil)), 10)
	handler := mw.LogRequest(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n, err := w.Write([]byte("abc"))
			assert.ErrorIs(t, err, io.ErrShortWrite)
			assert.Equal(t, 1, n)
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	handler.ServeHTTP(shortWriter{httptest.NewRecorder()}, req)
	assert.Contains(t, log.String(), "response_body_size=3 ")
}

func TestDashboardLinkLog(t *testing.T) {
	t.Parallel()

	var log bytes.Buffer

	mw := NewMiddleware(slog.New(slog.NewTextHandler(&log, nil)), 1024)
	handler := mw.LogRequest(http.NotFoundHandler())

	for _, url := range []string{"/api/v1/public/dashboards/private-token/view?password=private", "/api/v1/dashboards/id/links"} {
		req := httptest.NewRequest(
			http.MethodPost,
			url,
			bytes.NewBufferString(`{"password":"private"}`),
		)
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}

	assert.NotContains(t, log.String(), "private")
}
