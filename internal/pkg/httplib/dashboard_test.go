package httplib

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWriteDashboard проверяет заголовки и тело HTML-ответа.
func TestWriteDashboard(t *testing.T) {
	const (
		html      = "<h1>Дашборд</h1>"
		hash      = "sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU="
		otherHash = "sha256-ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0="
		csp       = "sandbox allow-scripts; default-src 'none'; script-src %s; " +
			"style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'self'"
	)

	for _, tt := range []struct {
		name   string
		hashes []string
		source string
	}{
		{
			name:   "valid hashes",
			hashes: []string{hash, hash + "' 'unsafe-inline", otherHash},
			source: "'" + hash + "' '" + otherHash + "'",
		},
		{
			name:   "invalid hashes",
			hashes: []string{"sha256-AAAA", strings.Replace(hash, "47", "4\n7", 1)},
			source: "'none'",
		},
		{name: "no hashes", source: "'none'"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			require.NoError(
				t,
				WriteDashboard(rec, strings.NewReader(html), tt.hashes),
			)

			require.Equal(t, "text/html", rec.Header().Get("Content-Type"))
			require.Equal(t, "inline", rec.Header().Get("Content-Disposition"))
			require.Equal(
				t,
				"nosniff",
				rec.Header().Get("X-Content-Type-Options"),
			)
			require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			require.Equal(
				t,
				fmt.Sprintf(csp, tt.source),
				rec.Header().Get("Content-Security-Policy"),
			)
			require.Equal(t, html, rec.Body.String())
		})
	}
}

func TestWriteDashboardVersion(t *testing.T) {
	const oldHTML = "<!doctype html><body>Сохранённая версия</body>"

	for _, tt := range []struct {
		name   string
		html   string
		hashes []string
	}{
		{name: "old version", html: oldHTML},
		{
			name:   "embedded click handler",
			html:   oldHTML + dashboardClickTag,
			hashes: []string{dashboardClickHash},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			require.NoError(
				t,
				WriteDashboardVersion(
					rec,
					strings.NewReader(tt.html),
					tt.hashes,
				),
			)
			require.Equal(t, oldHTML+dashboardClickTag, rec.Body.String())
			require.Contains(
				t,
				rec.Header().Get("Content-Security-Policy"),
				"script-src '"+dashboardClickHash+"'",
			)
		})
	}
}
