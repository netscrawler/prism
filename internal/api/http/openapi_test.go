package http

import (
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	openapi "support_bot/docs/api"
	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/web"

	"gopkg.in/yaml.v3"
)

// specPath указывает путь к опубликованной спецификации OpenAPI.
var specPath = "/api/v1/openapi.yaml"

// diffRoutes находит различия между маршрутами сервера и описанными маршрутами.
func diffRoutes(
	registered, documented []string,
) (notDocumented, notRegistered []string) {
	for _, r := range registered {
		if !slices.Contains(documented, r) {
			notDocumented = append(notDocumented, r)
		}
	}

	for _, d := range documented {
		if !slices.Contains(registered, d) {
			notRegistered = append(notRegistered, d)
		}
	}

	return notDocumented, notRegistered
}

// TestDiffRoutes проверяет различия маршрутов сервера и описания OpenAPI.
func TestDiffRoutes(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// registered — пути, зарегистрированные сервером.
		registered []string
		// documented — пути из OpenAPI-описания.
		documented []string
		// wantNotDoc — пути сервера без OpenAPI-описания.
		wantNotDoc []string
		// wantNotRegis — пути из OpenAPI без серверного маршрута.
		wantNotRegis []string
	}{
		{"match", []string{"GET /a"}, []string{"GET /a"}, nil, nil},
		{
			"extra registered",
			[]string{"GET /a", "POST /b"},
			[]string{"GET /a"},
			[]string{"POST /b"},
			nil,
		},
		{
			"extra documented",
			[]string{"GET /a"},
			[]string{"GET /a", "GET /c"},
			nil,
			[]string{"GET /c"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			nd, nr := diffRoutes(tt.registered, tt.documented)
			if !slices.Equal(nd, tt.wantNotDoc) ||
				!slices.Equal(nr, tt.wantNotRegis) {
				t.Fatalf("got %v, %v", nd, nr)
			}
		})
	}
}

// TestOpenAPI_MatchesRoutes проверяет соответствие маршрутов спецификации OpenAPI серверу.
func TestOpenAPI_MatchesRoutes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := New(
		&Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)

	var registered []string

	for _, r := range s.Router().Routes() {
		if r.Method == "" {
			continue
		}

		registered = append(registered, r.Method+" "+r.Pattern)
	}

	notDoc, notReg := diffRoutes(registered, documentedRoutes(t))
	for _, r := range notDoc {
		t.Errorf("route registered but missing in OpenAPI: %s", r)
	}

	for _, r := range notReg {
		t.Errorf("route in OpenAPI but not registered: %s", r)
	}
}

// documentedRoutes returns the method and path template of each OpenAPI operation.
func documentedRoutes(t *testing.T) []string {
	t.Helper()

	var spec struct {
		// Paths — пути, описанные в OpenAPI.
		Paths map[string]map[string]any `yaml:"paths"`
	}

	if err := yaml.Unmarshal(openapi.Spec, &spec); err != nil {
		t.Fatal(err)
	}

	var documented []string

	for path, ops := range spec.Paths {
		for m := range ops {
			if slices.Contains(
				[]string{"get", "post", "put", "patch", "delete", "head"},
				m,
			) {
				documented = append(documented, strings.ToUpper(m)+" "+path)
			}
		}
	}

	slices.Sort(documented)

	return documented
}

// TestOpenAPI_Served проверяет выдачу описания OpenAPI по HTTP.
func TestOpenAPI_Served(t *testing.T) {
	rec := serve(t, true, http.MethodGet, specPath)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); ct != "application/yaml" {
		t.Fatalf("content-type = %q", ct)
	}

	if !strings.HasPrefix(rec.Body.String(), "openapi: 3.1") {
		t.Fatalf("body = %q", rec.Body.String()[:20])
	}
}

// Таблица операций, запрещённых API-токену, не должна разъезжаться с маршрутами.
func TestSessionOnly_MatchesRoutes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := New(
		&Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)

	registered := map[string]bool{}
	for _, r := range s.Router().Routes() {
		registered[r.Method+" "+r.Pattern] = true
	}

	for _, p := range authmw.SessionOnly {
		if !registered[p] {
			t.Errorf("SessionOnly pattern %q is not a registered route", p)
		}
	}
}
