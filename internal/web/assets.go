package web

import (
	"bytes"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"

	"prism/internal/pkg/httplib"
)

//go:embed all:dist
var embeddedWeb embed.FS

var (
	reportPage = regexp.MustCompile(`^/reports/[0-9A-Fa-f-]+/?$`)
	editorPage = regexp.MustCompile(`^/reports/` + routeID + `/edit$`)
	uuidPage   = regexp.MustCompile(
		`^/(recipients|crons|alert-rules|users|groups|ldap-mappings)(/(new|` + routeUUID + `))?$`,
	)
	datasetPage = regexp.MustCompile(
		`^/datasets(/` + routeUUID + `(/(parameters|dependencies))?)?$`,
	)
	existingPage = regexp.MustCompile(
		`^/(chats|dashboards)(/` + routeUUID + `)?$`,
	)
	scriptPage    = regexp.MustCompile(`^/scripts(/(new|` + routeID + `))?$`)
	dashboardPage = regexp.MustCompile(
		`^/reports/` + routeID + `/dashboards/[a-z0-9_]{1,64}(/versions(/` + routeID + `)?)?$`,
	)
	moduleRetry = regexp.MustCompile(
		`^assets/retry-\d+/([A-Za-z0-9_-]+-[A-Za-z0-9_-]+\.js)$`,
	)
	hashedAsset = regexp.MustCompile(
		`^assets/[A-Za-z0-9_-]+-[A-Za-z0-9_-]+\.[A-Za-z0-9]+$`,
	)
)

const (
	routeID   = `([0-9]+|` + routeUUID + `)`
	routeUUID = `(?i:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`
	shellCSP  = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; " +
		"img-src 'self' data:; connect-src 'self'; frame-src 'self'; base-uri 'none'; " +
		"frame-ancestors 'none'; form-action 'self'"
)

// EmbeddedApp раздаёт кабинет из сборки, вложенной в бинарник.
func EmbeddedApp() http.Handler {
	bundle, err := fs.Sub(embeddedWeb, "dist/site")
	if err != nil {
		return http.NotFoundHandler()
	}

	return AppHandler(bundle)
}

// AppHandler раздаёт только хешированные ресурсы и страницы кабинета.
func AppHandler(bundle fs.FS) http.Handler {
	index, indexErr := fs.ReadFile(bundle, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if indexErr != nil ||
			(r.Method != http.MethodGet && r.Method != http.MethodHead) {
			http.NotFound(w, r)

			return
		}

		name := strings.TrimPrefix(r.URL.Path, "/")
		// Отдельный путь обновляет URL всего дерева относительных импортов в браузере.
		if match := moduleRetry.FindStringSubmatch(name); match != nil {
			name = "assets/" + match[1]
		}

		if hashedAsset.MatchString(name) {
			file, err := fs.ReadFile(bundle, name)
			if err != nil {
				http.NotFound(w, r)

				return
			}

			w.Header().Set(httplib.XContentTypeOptions, "nosniff")
			w.Header().
				Set(httplib.CacheControl, "public, max-age=31536000, immutable")
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(file))

			return
		}

		var known bool

		switch r.URL.Path {
		case "/",
			"/login",
			"/password",
			"/exploration",
			"/profile",
			"/profile/tokens",
			"/reports/new",
			"/audit",
			"/integrations",
			"/system":
			known = true
		default:
			known = reportPage.MatchString(r.URL.Path) ||
				uuidPage.MatchString(r.URL.EscapedPath()) ||
				datasetPage.MatchString(r.URL.EscapedPath()) ||
				existingPage.MatchString(r.URL.EscapedPath()) ||
				scriptPage.MatchString(r.URL.EscapedPath()) ||
				editorPage.MatchString(r.URL.EscapedPath()) ||
				dashboardPage.MatchString(r.URL.EscapedPath())
		}

		if !known {
			w.Header().Set(httplib.Vary, httplib.Accept)

			if !isUnknownPage(r, name) {
				http.NotFound(w, r)

				return
			}
		}

		w.Header().Set(httplib.CacheControl, "no-cache")
		writeShell(w, r, index, shellCSP, known)
	})
}

func isUnknownPage(r *http.Request, name string) bool {
	first, _, _ := strings.Cut(name, "/")
	switch first {
	case "api", "assets", "debug", "metrics", "healthz", "readyz":
		return false
	}

	return path.Ext(strings.TrimSuffix(name, "/")) == "" &&
		strings.Contains(r.Header.Get(httplib.Accept), "text/html")
}

// SharedDashboard отдаёт только оболочку с проверенным списком сайтов для встраивания.
func SharedDashboard(w http.ResponseWriter, r *http.Request, origins []string) {
	index, err := embeddedWeb.ReadFile("dist/site/index.html")
	if err != nil {
		http.NotFound(w, r)

		return
	}

	policy := shellCSP
	if len(origins) > 0 {
		policy = strings.Replace(
			shellCSP,
			"frame-ancestors 'none'",
			"frame-ancestors "+strings.Join(origins, " "),
			1,
		)
	}

	writeShell(w, r, index, policy, true)
}

func writeShell(
	w http.ResponseWriter,
	r *http.Request,
	index []byte,
	policy string,
	known bool,
) {
	w.Header().Set(httplib.ContentType, "text/html; charset=utf-8")
	w.Header().Set(httplib.ContentSecurityPolicy, policy)
	w.Header().Set(httplib.XContentTypeOptions, "nosniff")

	if !known {
		w.WriteHeader(http.StatusNotFound)
	}

	if r.Method == http.MethodGet {
		if _, err := w.Write(index); err != nil {
			slog.DebugContext(
				r.Context(),
				"write embedded page",
				"error",
				err,
			)
		}
	}
}
