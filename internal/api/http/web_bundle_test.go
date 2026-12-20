package http

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"prism/internal/api/http/handlers"
	"prism/internal/web"
)

func TestWebBundleRouting(t *testing.T) {
	bundle := fstest.MapFS{
		"index.html": {
			Data: []byte("<!doctype html><title>Кабинет</title>"),
		},
		"assets/app-abc.js": {Data: []byte("export {}")},
	}
	log := slog.New(slog.DiscardHandler)

	for _, enabled := range []bool{false, true} {
		configured := New(
			&Config{MaxBodyBytes: 1024},
			&web.Config{Enabled: enabled},
			handlers.NewHandler(notFoundProvider{}, log),
			testWeb(log),
			log,
		)
		_, pattern := configured.Router().
			Mux().
			Handler(httptest.NewRequest(http.MethodGet, "/reports/42", http.NoBody))

		if registered := pattern == "/"; registered != enabled {
			t.Fatalf("SPA registered=%t at web.enabled=%t", registered, enabled)
		}

		s := New(&Config{MaxBodyBytes: 1024}, &web.Config{Enabled: false},
			handlers.NewHandler(notFoundProvider{}, log), testWeb(log), log)
		if enabled {
			s.Router().Mux().Handle("/", web.AppHandler(bundle))
		}

		for _, tc := range []struct {
			method, url, mime, cache string
			status                   int
			shell                    bool
		}{
			{"GET", "/", "text/html", "no-cache", 200, true},
			{"GET", "/reports/42", "text/html", "no-cache", 200, true},
			{"HEAD", "/reports/42", "text/html", "no-cache", 200, true},
			{"GET", "/scripts", "text/html", "no-cache", 200, true},
			{"GET", "/scripts/new", "text/html", "no-cache", 200, true},
			{"GET", "/scripts/00000000-0000-4000-8000-000000000002", "text/html", "no-cache", 200, true},
			{"HEAD", "/scripts/42", "text/html", "no-cache", 200, true},
			{"GET", "/scripts/bad", "text/html", "no-cache", 404, true},
			{"GET", "/unknown-page", "text/html", "no-cache", 404, true},
			{"GET", "/assets/app-abc.js", "javascript", "public, max-age=31536000, immutable", 200, true},
			{"GET", "/assets/old-abc.js", "text/plain", "", 404, false},
			{"POST", "/reports/42", "text/plain", "", 404, false},
			{"GET", "/metrics", "text/plain", "", 404, false},
			{"GET", "/healthz", "text/plain", "", 404, false},
			{"GET", "/readyz", "text/plain", "", 404, false},
			{"GET", "/api/v1/missing", "application/json", "no-store", 404, false},
			{"GET", "/api/v1/public/report/token", "application/json", "no-store", 404, false},
			{"GET", "/api/v1/openapi.yaml", "yaml", "", 200, false},
		} {
			r := httptest.NewRequest(tc.method, tc.url, http.NoBody)
			r.Header.Set("Accept", "text/html")

			w := httptest.NewRecorder()
			s.Router().Mux().ServeHTTP(w, r)

			status, mime, cache := tc.status, tc.mime, tc.cache
			if !enabled && tc.shell {
				status, mime, cache = 404, "text/plain", ""
			}

			if w.Code != status ||
				!strings.Contains(w.Header().Get("Content-Type"), mime) ||
				(cache != "" && w.Header().Get("Cache-Control") != cache) {
				t.Errorf(
					"enabled=%t %s %s: got %d %v, want %d %s %s",
					enabled,
					tc.method,
					tc.url,
					w.Code,
					w.Header(),
					status,
					mime,
					cache,
				)
			}

			csp := w.Header().Get("Content-Security-Policy")
			if enabled && tc.shell && tc.mime == "text/html" &&
				(!strings.Contains(csp, "frame-ancestors 'none'") || !strings.Contains(csp, "default-src 'none'")) {
				t.Errorf("%s: missing shell CSP: %q", tc.url, csp)
			}
		}
	}
}
