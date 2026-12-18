package web_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"support_bot/internal/web"

	"github.com/stretchr/testify/require"
)

// TestSessionPageRoutes проверяет раздачу оболочки на страницах сессии.
func TestSessionPageRoutes(t *testing.T) {
	t.Parallel()

	const shell = "<!doctype html><title>Кабинет</title>"

	app := web.AppHandler(fstest.MapFS{"index.html": {Data: []byte(shell)}})

	for _, tt := range []struct {
		method string
		path   string
		status int
		body   string
	}{
		{http.MethodGet, "/login", http.StatusOK, shell},
		{http.MethodGet, "/password", http.StatusOK, shell},
		{http.MethodGet, "/profile", http.StatusOK, shell},
		{http.MethodHead, "/login", http.StatusOK, ""},
		{http.MethodHead, "/password", http.StatusOK, ""},
		{http.MethodHead, "/profile", http.StatusOK, ""},
		{http.MethodPost, "/login", http.StatusNotFound, "404 page not found\n"},
		{http.MethodPost, "/password", http.StatusNotFound, "404 page not found\n"},
		{http.MethodPost, "/profile", http.StatusNotFound, "404 page not found\n"},
		{http.MethodGet, "/profile/unknown", http.StatusNotFound, shell},
		{http.MethodHead, "/profile/unknown", http.StatusNotFound, ""},
	} {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, http.NoBody)
			req.Header.Set("Accept", "text/html")

			resp := httptest.NewRecorder()
			app.ServeHTTP(resp, req)

			require.Equal(t, tt.status, resp.Code)
			require.Equal(t, tt.body, resp.Body.String())
		})
	}
}
