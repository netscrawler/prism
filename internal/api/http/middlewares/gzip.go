// Package middlewares содержит промежуточные обработчики HTTP-сервера.
package middlewares

import (
	"compress/gzip"
	"net/http"
	"strings"

	"prism/internal/pkg/httplib"
)

// gzipResponseWriter сжимает тело HTTP-ответа через gzip.
type gzipResponseWriter struct {
	// http хранит значение http.
	http.ResponseWriter

	// gw хранит значение gw.
	gw *gzip.Writer
}

// Write записывает тело ответа и учитывает отправленные байты.
func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	return w.gw.Write(b)
}

// WriteHeader записывает HTTP-статус и сохраняет его для журнала.
func (w *gzipResponseWriter) WriteHeader(status int) {
	w.Header().Del(httplib.ContentLength)
	w.ResponseWriter.WriteHeader(status)
}

// Gzip compresses the response body when the client sends
// Accept-Encoding: gzip.
func (mw *MW) Gzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get(httplib.AcceptEncoding), "gzip") {
			next.ServeHTTP(w, r)

			return
		}

		w.Header().Set(httplib.ContentEncoding, "gzip")
		w.Header().Add(httplib.Vary, httplib.AcceptEncoding)

		gw := gzip.NewWriter(w)
		defer gw.Close()

		next.ServeHTTP(&gzipResponseWriter{ResponseWriter: w, gw: gw}, r)
	})
}
