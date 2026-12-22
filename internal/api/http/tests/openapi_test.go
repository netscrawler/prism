package tests

import (
	"bytes"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	openapi "prism/api"
	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/pkg/httplib"
	"prism/internal/web"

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
	s := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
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

	return slices.Sorted(maps.Keys(documentedOperationIDs(t)))
}

// documentedOperationIDs сопоставляет метод и путь с именем операции OpenAPI.
func documentedOperationIDs(t *testing.T) map[string]string {
	t.Helper()

	var spec struct {
		// Paths — пути, описанные в OpenAPI.
		Paths map[string]map[string]any `yaml:"paths"`
	}

	if err := yaml.Unmarshal(openapi.Spec, &spec); err != nil {
		t.Fatal(err)
	}

	documented := make(map[string]string)

	for path, ops := range spec.Paths {
		for method, value := range ops {
			switch method {
			case "get", "post", "put", "patch", "delete", "head",
				"options", "trace":
				op, _ := value.(map[string]any)
				id, _ := op["operationId"].(string)

				documented[strings.ToUpper(method)+" "+path] = id
			}
		}
	}

	return documented
}

// checkOperationIDs выявляет операции без имени и совпадения имён в SDK.
func checkOperationIDs(operations map[string]string) error {
	seen := make(map[string]string)
	for route, id := range operations {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("%s: missing operationId", route)
		}

		if other, ok := seen[id]; ok {
			return fmt.Errorf(
				"%s and %s share operationId %q",
				route,
				other,
				id,
			)
		}

		seen[id] = route
	}

	return nil
}

// TestOpenAPI_OperationIDs проверяет имена методов клиента, включая выдачу YAML.
func TestOpenAPI_OperationIDs(t *testing.T) {
	operations := documentedOperationIDs(t)
	if err := checkOperationIDs(operations); err != nil {
		t.Fatal(err)
	}

	for route, want := range map[string]string{
		"GET /api/v1/public/report/{token}":     "getPublicReport",
		"GET /api/v1/reports/{id}":              "getReport",
		"PUT /api/v1/reports/{id}":              "saveReport",
		"POST /api/v1/runs/preview":             "previewRun",
		"POST /api/v1/runs/{id}/preview/render": "renderPreviewLayout",
		"POST /api/v1/runs/test":                "testDraftRun",
	} {
		if got := operations[route]; got != want {
			t.Errorf("%s: operationId = %q, want %q", route, got, want)
		}
	}
}

// TestOpenAPI_DuplicateOperationID проверяет отказ при повторении имени.
func TestOpenAPI_DuplicateOperationID(t *testing.T) {
	err := checkOperationIDs(map[string]string{
		"GET /first":  "getItem",
		"GET /second": "getItem",
	})
	if err == nil {
		t.Fatal("duplicate operationId accepted")
	}
}

// TestOpenAPI_Served проверяет выдачу описания OpenAPI по HTTP.
func TestOpenAPI_Served(t *testing.T) {
	rec := serve(t, true, http.MethodGet, specPath)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	if ct := rec.Header().Get(httplib.ContentType); ct != "application/yaml" {
		t.Fatalf("content-type = %q", ct)
	}

	if !bytes.HasPrefix(rec.Body.Bytes(), []byte("openapi: 3.1")) {
		t.Fatal("expected an OpenAPI 3.1 document")
	}

	if !bytes.Equal(rec.Body.Bytes(), openapi.Spec) {
		t.Fatal("response differs from api/openapi.yaml")
	}
}

// Таблица операций, запрещённых API-токену, не должна разъезжаться с маршрутами.
func TestSessionOnly_MatchesRoutes(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	s := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		testWeb(log),
		log,
	)

	registered := map[string]bool{}
	for _, r := range s.Router().Routes() {
		registered[r.Method+" "+r.Pattern] = true
	}

	for _, p := range middlewares.SessionOnly {
		if !registered[p] {
			t.Errorf("SessionOnly pattern %q is not a registered route", p)
		}
	}
}
