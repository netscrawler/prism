package web_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"prism/internal/pkg/httplib"
	"prism/internal/web"

	"github.com/stretchr/testify/require"
)

// TestShellPageRoutes проверяет раздачу оболочки по прямым ссылкам.
func TestShellPageRoutes(t *testing.T) {
	t.Parallel()

	const (
		shell = "<!doctype html><title>Кабинет</title>"
		uuid  = "00000000-0000-0000-0000-00000000000A"
	)

	app := web.AppHandler(fstest.MapFS{"index.html": {Data: []byte(shell)}})

	for _, tt := range []struct {
		method string
		path   string
		status int
		body   string
	}{
		{http.MethodGet, "/dashboards", http.StatusOK, shell},
		{http.MethodGet, "/dashboards/" + uuid, http.StatusOK, shell},
		{http.MethodHead, "/dashboards/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/dashboards/42", http.StatusNotFound, shell},
		{http.MethodGet, "/dashboards/" + uuid + "%2Fedit", http.StatusNotFound, shell},
		{http.MethodGet, "/exploration", http.StatusOK, shell},
		{http.MethodGet, "/datasets", http.StatusOK, shell},
		{http.MethodGet, "/datasets/" + uuid, http.StatusOK, shell},
		{http.MethodHead, "/datasets/" + uuid + "/parameters", http.StatusOK, ""},
		{http.MethodGet, "/datasets/" + uuid + "/dependencies", http.StatusOK, shell},
		{http.MethodGet, "/datasets/42", http.StatusNotFound, shell},
		{http.MethodGet, "/datasets/" + uuid + "%2Fparameters", http.StatusNotFound, shell},
		{http.MethodGet, "/chats", http.StatusOK, shell},
		{http.MethodGet, "/chats/new", http.StatusNotFound, shell},
		{http.MethodHead, "/chats/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/chats/bad", http.StatusNotFound, shell},
		{http.MethodGet, "/chats/123", http.StatusNotFound, shell},
		{http.MethodGet, "/recipients", http.StatusOK, shell},
		{http.MethodGet, "/recipients/new", http.StatusOK, shell},
		{http.MethodHead, "/recipients/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/recipients/bad", http.StatusNotFound, shell},
		{http.MethodGet, "/recipients/123", http.StatusNotFound, shell},
		{http.MethodGet, "/crons", http.StatusOK, shell},
		{http.MethodGet, "/crons/new", http.StatusOK, shell},
		{http.MethodHead, "/crons/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/crons/bad", http.StatusNotFound, shell},
		{http.MethodGet, "/crons/123", http.StatusNotFound, shell},
		{http.MethodGet, "/alert-rules", http.StatusOK, shell},
		{http.MethodGet, "/alert-rules/new", http.StatusOK, shell},
		{http.MethodHead, "/alert-rules/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/alert-rules/bad", http.StatusNotFound, shell},
		{http.MethodGet, "/alert-rules/123", http.StatusNotFound, shell},
		{http.MethodGet, "/ldap-mappings", http.StatusOK, shell},
		{http.MethodGet, "/ldap-mappings/new", http.StatusOK, shell},
		{http.MethodHead, "/ldap-mappings/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/ldap-mappings/123", http.StatusNotFound, shell},
		{http.MethodGet, "/ldap-tombstones", http.StatusNotFound, shell},
		{http.MethodHead, "/ldap-tombstones", http.StatusNotFound, ""},
		{http.MethodGet, "/audit", http.StatusOK, shell},
		{http.MethodHead, "/system", http.StatusOK, ""},
		{http.MethodGet, "/integrations", http.StatusOK, shell},
		{http.MethodGet, "/audit/42", http.StatusNotFound, shell},
		{http.MethodGet, "/ldap-tombstones/" + uuid, http.StatusNotFound, shell},
		{http.MethodGet, "/groups", http.StatusOK, shell},
		{http.MethodGet, "/groups/new", http.StatusOK, shell},
		{http.MethodGet, "/groups/" + uuid, http.StatusOK, shell},
		{http.MethodHead, "/groups/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/groups/123", http.StatusNotFound, shell},
		{http.MethodGet, "/users", http.StatusOK, shell},
		{http.MethodGet, "/users/new", http.StatusOK, shell},
		{http.MethodHead, "/users/" + uuid, http.StatusOK, ""},
		{http.MethodGet, "/users/bad", http.StatusNotFound, shell},
		{http.MethodGet, "/users/123", http.StatusNotFound, shell},
		{http.MethodGet, "/login", http.StatusOK, shell},
		{http.MethodGet, "/password", http.StatusOK, shell},
		{http.MethodGet, "/profile", http.StatusOK, shell},
		{http.MethodGet, "/profile/tokens", http.StatusOK, shell},
		{http.MethodHead, "/login", http.StatusOK, ""},
		{http.MethodHead, "/password", http.StatusOK, ""},
		{http.MethodHead, "/profile", http.StatusOK, ""},
		{http.MethodPost, "/login", http.StatusNotFound, "404 page not found\n"},
		{http.MethodPost, "/password", http.StatusNotFound, "404 page not found\n"},
		{http.MethodPost, "/profile", http.StatusNotFound, "404 page not found\n"},
		{http.MethodGet, "/profile/unknown", http.StatusNotFound, shell},
		{http.MethodHead, "/profile/unknown", http.StatusNotFound, ""},
		{http.MethodGet, "/reports/new", http.StatusOK, shell},
		{http.MethodGet, "/reports/42/edit", http.StatusOK, shell},
		{http.MethodHead, "/reports/" + uuid + "/edit", http.StatusOK, ""},
		{http.MethodGet, "/reports/abc/edit", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42%2Fedit", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42/dashboards/sla_2", http.StatusOK, shell},
		{http.MethodGet, "/reports/42/dashboards/sla_2/versions", http.StatusOK, shell},
		{http.MethodGet, "/reports/42/dashboards/sla_2/versions/", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42/dashboards/a-b/versions", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/" + uuid + "/dashboards/sla/versions/" + uuid, http.StatusOK, shell},
		{http.MethodHead, "/reports/42/dashboards/sla/versions/15", http.StatusOK, ""},
		{http.MethodGet, "/reports/abc/dashboards/sla", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42/dashboards/a-b", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42/dashboards/sla%2Fversions/15", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42/dashboards/sla/versions/abc", http.StatusNotFound, shell},
		{http.MethodGet, "/reports/42/dashboards/sla/versions/15/", http.StatusNotFound, shell},
	} {
		t.Run(tt.method+tt.path, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tt.method, tt.path, http.NoBody)
			req.Header.Set(httplib.Accept, "text/html")

			resp := httptest.NewRecorder()
			app.ServeHTTP(resp, req)

			require.Equal(t, tt.status, resp.Code)
			require.Equal(t, tt.body, resp.Body.String())

			if tt.status == http.StatusOK {
				csp := resp.Header().Get(httplib.ContentSecurityPolicy)
				require.Contains(t, csp, "frame-src 'self';")
				require.Contains(t, csp, "img-src 'self' data:;")
				require.Equal(t, 1, strings.Count(csp, "data:"))
			}
		})
	}
}

// TestModuleRetry проверяет, что повтор доступен только для хешированных модулей.
func TestModuleRetry(t *testing.T) {
	t.Parallel()

	app := web.AppHandler(
		fstest.MapFS{
			"index.html":         {Data: []byte("shell")},
			"assets/home-abc.js": {Data: []byte("module")},
		},
	)
	for _, tt := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/assets/retry-1/home-abc.js", http.StatusOK},
		{http.MethodHead, "/assets/retry-12/home-abc.js", http.StatusOK},
		{http.MethodGet, "/assets/retry-x/home-abc.js", http.StatusNotFound},
		{http.MethodGet, "/assets/retry-2/missing-abc.js", http.StatusNotFound},
		{http.MethodGet, "/assets/retry-3/../index.html", http.StatusNotFound},
		{http.MethodPost, "/assets/retry-1/home-abc.js", http.StatusNotFound},
	} {
		response := httptest.NewRecorder()
		app.ServeHTTP(
			response,
			httptest.NewRequest(tt.method, tt.path, http.NoBody),
		)
		require.Equal(t, tt.status, response.Code, tt.path)

		if tt.status == http.StatusOK && tt.method == http.MethodGet {
			require.Equal(t, "module", response.Body.String())
		} else {
			require.NotContains(t, response.Body.String(), "shell")
		}
	}
}
