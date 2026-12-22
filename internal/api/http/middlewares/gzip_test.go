package middlewares

import (
	"compress/gzip"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"prism/internal/pkg/httplib"
)

// TestMW_Gzip_CompressesWhenAccepted проверяет сжатие ответа при поддержке gzip клиентом.
func TestMW_Gzip_CompressesWhenAccepted(t *testing.T) {
	mw := NewMiddleware(slog.Default(), 1024)

	handler := mw.Gzip(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("hello world"))
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	req.Header.Set(httplib.AcceptEncoding, "gzip")

	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if ce := rec.Header().Get(httplib.ContentEncoding); ce != "gzip" {
		t.Fatalf("got Content-Encoding %q, want gzip", ce)
	}

	gr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("response body is not valid gzip: %v", err)
	}
	defer gr.Close()

	got, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("failed to read gzip body: %v", err)
	}

	if string(got) != "hello world" {
		t.Fatalf("got body %q, want %q", got, "hello world")
	}
}

// TestMW_Gzip_PassesThroughWhenNotAccepted проверяет ответ без gzip для клиента без поддержки сжатия.
func TestMW_Gzip_PassesThroughWhenNotAccepted(t *testing.T) {
	mw := NewMiddleware(slog.Default(), 1024)

	handler := mw.Gzip(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte("hello world"))
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if ce := rec.Header().Get(httplib.ContentEncoding); ce != "" {
		t.Fatalf("got Content-Encoding %q, want empty", ce)
	}

	if rec.Body.String() != "hello world" {
		t.Fatalf("got body %q, want %q", rec.Body.String(), "hello world")
	}
}
