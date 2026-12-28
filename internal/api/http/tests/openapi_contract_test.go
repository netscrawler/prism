package tests

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"log/slog"
	"maps"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	openapi "prism/api"
	http2 "prism/internal/api/http"
	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/store"
	"prism/internal/testpostgres"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const (
	openAPIContractURL = "https://example.test/api/openapi.json"
)

type openAPIObject = map[string]any

type openAPIContract struct {
	document openAPIObject
	compiler *jsonschema.Compiler
}

func newOpenAPIContract(t *testing.T) openAPIContract {
	t.Helper()

	var document openAPIObject

	require.NoError(t, yaml.Unmarshal(openapi.Spec, &document))

	encoded, err := json.Marshal(document)
	require.NoError(t, err)

	raw, err := jsonschema.UnmarshalJSON(bytes.NewReader(encoded))
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	require.NoError(t, compiler.AddResource(openAPIContractURL, raw))

	return openAPIContract{document: raw.(openAPIObject), compiler: compiler}
}

func openAPIPointer(tokens ...string) jsontext.Pointer {
	var pointer jsontext.Pointer

	for _, token := range tokens {
		pointer = pointer.AppendToken(token)
	}

	return pointer
}

func openAPIObjectAt(object openAPIObject, keys ...string) openAPIObject {
	for _, key := range keys {
		object, _ = object[key].(openAPIObject)
	}

	return object
}

func (c openAPIContract) schema(
	t *testing.T,
	path jsontext.Pointer,
) *jsonschema.Schema {
	t.Helper()

	fragment := url.URL{Fragment: string(path)}
	schema, err := c.compiler.Compile(openAPIContractURL + fragment.String())
	require.NoError(t, err, "%s", path)

	return schema
}

// TestOpenAPI_Authentication проверяет альтернативы cookie+CSRF и Bearer для API.
func TestOpenAPI_Authentication(t *testing.T) {
	contract := newOpenAPIContract(t)

	for _, route := range newServer().PermRoutes() {
		operation := route.Method + " " + route.Pattern
		t.Run(operation, func(t *testing.T) {
			method := strings.ToLower(route.Method)
			description := openAPIObjectAt(
				contract.document,
				"paths",
				route.Pattern,
				method,
			)
			cookie := openAPIObject{"cookieAuth": []any{}}
			// Чтение вариантов параметра может поставить пересчёт в очередь.
			if route.Method != http.MethodGet &&
				route.Method != http.MethodHead ||
				route.Pattern == "/api/v1/reports/{id}/params/{name}/options" {
				cookie["csrfToken"] = []any{}
			}

			want := []any{cookie}
			if !slices.Contains(middlewares.SessionOnly, operation) {
				want = append(want, openAPIObject{"bearerAuth": []any{}})
			}

			require.ElementsMatch(t, want, description["security"])
		})
	}
}

// TestOpenAPI_ContractExamples проверяет примеры тел запросов и ответов по их схемам.
func TestOpenAPI_ContractExamples(t *testing.T) {
	contract := newOpenAPIContract(t)

	for name, schema := range openAPIObjectAt(contract.document, "components", "schemas") {
		path := openAPIPointer("components", "schemas", name)
		contract.schema(t, path)
		contract.checkSchemaExamples(t, path, schema)
	}

	for _, kind := range []string{"requestBodies", "responses"} {
		for name, component := range openAPIObjectAt(contract.document, "components", kind) {
			contract.checkContent(
				t,
				openAPIPointer("components", kind, name),
				component,
			)
		}
	}

	for _, operation := range documentedRoutes(t) {
		method, path, _ := strings.Cut(operation, " ")

		method = strings.ToLower(method)

		description := openAPIObjectAt(contract.document, "paths", path, method)

		if content, exists := description["requestBody"]; exists {
			contract.checkContent(
				t,
				openAPIPointer("paths", path, method, "requestBody"),
				content,
			)
		}

		responses := openAPIObjectAt(description, "responses")
		require.NotEmpty(t, responses, "%s", operation)

		for status, response := range responses {
			// Ответ 204 не содержит тела.
			if status == "204" {
				require.NotContains(
					t,
					response,
					"content",
					"%s %s",
					operation,
					status,
				)

				continue
			}

			contract.checkContent(
				t,
				openAPIPointer("paths", path, method, "responses", status),
				response,
			)
		}
	}
}

func (c openAPIContract) checkContent(
	t *testing.T,
	path jsontext.Pointer,
	body any,
) {
	t.Helper()

	object := body.(openAPIObject)
	if ref, ok := object["$ref"].(string); ok {
		// Компонент проверяется один раз в собственном разделе.
		c.reference(t, ref)

		return
	}

	content := openAPIObjectAt(object, "content")
	require.NotEmpty(t, content, "%s/content", path)

	for name, raw := range content {
		media := raw.(openAPIObject)
		mediaPath := path.AppendToken("content").AppendToken(name)
		schemaPath := mediaPath.AppendToken("schema")
		schema := c.schema(t, schemaPath)
		c.checkSchemaExamples(t, schemaPath, media["schema"])

		if example, exists := media["example"]; exists {
			require.NoError(
				t,
				schema.Validate(example),
				"%s/example",
				mediaPath,
			)
		}

		for name, raw := range openAPIObjectAt(media, "examples") {
			entry := raw.(openAPIObject)
			if ref, ok := entry["$ref"].(string); ok {
				_, entry = c.reference(t, ref)
			}

			example, exists := entry["value"]
			require.True(
				t,
				exists,
				"%s/examples/%s must provide an inline value",
				mediaPath,
				name,
			)
			require.NoError(
				t,
				schema.Validate(example),
				"%s/examples/%s",
				mediaPath,
				name,
			)
		}
	}
}

func (c openAPIContract) checkSchemaExamples(
	t *testing.T,
	path jsontext.Pointer,
	raw any,
) {
	t.Helper()

	schema, _ := raw.(openAPIObject)
	if example, exists := schema["example"]; exists {
		require.NoError(
			t,
			c.schema(t, path).Validate(example),
			"%s/example",
			path,
		)
	}

	if examples, ok := schema["examples"].([]any); ok {
		for index, example := range examples {
			require.NoError(
				t,
				c.schema(t, path).Validate(example),
				"%s/examples/%d",
				path,
				index,
			)
		}
	}

	for _, keyword := range []string{"properties", "patternProperties", "$defs", "dependentSchemas"} {
		for name, nested := range openAPIObjectAt(schema, keyword) {
			c.checkSchemaExamples(
				t,
				path.AppendToken(keyword).AppendToken(name),
				nested,
			)
		}
	}

	for _, keyword := range []string{"allOf", "anyOf", "oneOf", "prefixItems"} {
		if nested, ok := schema[keyword].([]any); ok {
			for index, node := range nested {
				c.checkSchemaExamples(
					t,
					path.AppendToken(keyword).AppendToken(strconv.Itoa(index)),
					node,
				)
			}
		}
	}

	for _, keyword := range []string{
		"items", "additionalProperties", "unevaluatedItems", "unevaluatedProperties",
		"propertyNames", "contains", "not", "if", "then", "else",
	} {
		if nested, exists := schema[keyword]; exists {
			c.checkSchemaExamples(t, path.AppendToken(keyword), nested)
		}
	}
}

func (c openAPIContract) reference(
	t *testing.T,
	ref string,
) (jsontext.Pointer, openAPIObject) {
	t.Helper()

	fragment, local := strings.CutPrefix(ref, "#")
	require.True(t, local, "ожидается локальная ссылка %s", ref)

	path := jsontext.Pointer(fragment)
	object := openAPIObjectAt(c.document, slices.Collect(path.Tokens())...)
	require.NotNil(t, object, "%s", ref)

	return path, object
}

// validateOpenAPIResponse проверяет реальный HTTP-ответ по схеме статуса и Content-Type операции.
func validateOpenAPIResponse(
	t *testing.T,
	operation string,
	response *httptest.ResponseRecorder,
) {
	t.Helper()

	contract := newOpenAPIContract(t)
	method, path, _ := strings.Cut(operation, " ")

	method = strings.ToLower(method)

	status := strconv.Itoa(response.Code)
	location := openAPIPointer("paths", path, method, "responses", status)
	description := openAPIObjectAt(
		contract.document,
		"paths",
		path,
		method,
		"responses",
		status,
	)
	require.NotNil(t, description, "%s %s", operation, status)

	if ref, ok := description["$ref"].(string); ok {
		location, _ = contract.reference(t, ref)
	}

	media, _, err := mime.ParseMediaType(
		response.Header().Get(httplib.ContentType),
	)
	require.NoError(t, err)

	payload, err := jsonschema.UnmarshalJSON(
		bytes.NewReader(response.Body.Bytes()),
	)
	require.NoError(t, err)

	schema := contract.schema(
		t,
		location.AppendToken("content").
			AppendToken(media).
			AppendToken("schema"),
	)
	require.NoError(t, schema.Validate(payload), "%s %s", operation, status)
}

// TestOpenAPI_F02Schemas проверяет обязательные метаданные и закрытые проекции UI-41.
func TestOpenAPI_F02Schemas(t *testing.T) {
	contract := newOpenAPIContract(t)
	t.Run("Me", func(t *testing.T) {
		schema := contract.schema(
			t,
			openAPIPointer("components", "schemas", "Me"),
		)
		profile := maps.Clone(
			openAPIObjectAt(
				contract.document,
				"components",
				"schemas",
				"Me",
				"example",
			),
		)
		require.NoError(t, schema.Validate(profile))

		delete(profile, "report_timezone")
		require.Error(t, schema.Validate(profile), "missing report_timezone")

		profile["report_timezone"] = ""
		require.Error(t, schema.Validate(profile), "empty report_timezone")
	})

	t.Run("ReportViewer", func(t *testing.T) {
		schema := contract.schema(
			t,
			openAPIPointer("components", "schemas", "ReportViewer"),
		)
		definition := openAPIObjectAt(
			contract.document,
			"components",
			"schemas",
			"ReportViewer",
		)
		examples, ok := definition["examples"].([]any)
		require.True(t, ok)
		require.Len(t, examples, 2)

		live, ok := examples[0].(openAPIObject)
		require.True(t, ok)

		disabled, ok := examples[1].(openAPIObject)
		require.True(t, ok)
		require.Equal(t, true, live["live_enabled"])
		require.Equal(t, false, disabled["live_enabled"])
		require.NoError(t, schema.Validate(live))
		require.NoError(t, schema.Validate(disabled))

		withoutActive := maps.Clone(live)
		delete(withoutActive, "active")
		require.Error(t, schema.Validate(withoutActive), "missing active")

		withoutLive := maps.Clone(disabled)
		delete(withoutLive, "live_enabled")
		require.Error(t, schema.Validate(withoutLive), "missing live_enabled")

		withoutTTL := maps.Clone(live)
		delete(withoutTTL, "cache_ttl_minutes")
		require.Error(
			t,
			schema.Validate(withoutTTL),
			"missing TTL when live is enabled",
		)

		disabledWithTTL := maps.Clone(disabled)

		disabledWithTTL["cache_ttl_minutes"] = 10
		require.Error(
			t,
			schema.Validate(disabledWithTTL),
			"TTL when live is disabled",
		)

		for _, ttl := range []any{0, 1441, nil, 1.5} {
			report := maps.Clone(live)

			report["cache_ttl_minutes"] = ttl
			require.Error(t, schema.Validate(report), "TTL %v", ttl)
		}

		for _, ttl := range []int{1, 1440} {
			report := maps.Clone(live)

			report["cache_ttl_minutes"] = ttl
			require.NoError(t, schema.Validate(report), "TTL %d", ttl)
		}

		for _, name := range []string{"dsl", "access", "layout", "x-ui"} {
			report := maps.Clone(live)

			report[name] = openAPIObject{}
			require.Error(
				t,
				schema.Validate(report),
				"internal report field %s",
				name,
			)
		}

		parameter := openAPIObject{
			"name":        "region",
			"type":        "string",
			"required":    true,
			"has_options": true,
		}
		report := maps.Clone(live)

		report["parameters"] = []any{parameter}
		require.NoError(t, schema.Validate(report))

		delete(parameter, "has_options")
		require.Error(t, schema.Validate(report), "missing has_options")

		parameter["has_options"] = false

		require.NoError(t, schema.Validate(report))

		for _, name := range []string{"options_from", "pattern", "sql", "table"} {
			parameter[name] = "internal"
			require.Error(
				t,
				schema.Validate(report),
				"internal parameter field %s",
				name,
			)
			delete(parameter, name)
		}
	})
}

// TestOpenAPI_F02ReportMetadata проверяет метаданные профиля и отчёта для UI-41.
func TestOpenAPI_F02ReportMetadata(t *testing.T) {
	const (
		reportTimezone = "America/New_York"
		reportsPath    = "/api/v1/reports"
		detailPath     = reportsPath + "/{id}"
	)

	pool := testpostgres.NewPool(t, testMigrations)
	log := slog.New(slog.DiscardHandler)
	fixture := webRunFixture{pool: pool, sessions: auth.NewSessions(pool)}
	deps := testWeb(log)

	deps.Sessions = fixture.sessions
	deps.Auth = handlers.NewAuthHandler(
		auth.NewLogin(pool),
		fixture.sessions,
		nil,
		"",
		reportTimezone,
		false,
		4096,
		log,
	)
	deps.Reports = handlers.NewReportsHandler(
		service.NewReportReader(pool),
		nil,
		nil,
		log,
	)

	mux := http2.New(
		&http2.Config{MaxBodyBytes: 4096},
		&web.Config{Enabled: true},
		nil,
		deps,
		log,
	).Router().
		Mux()

	roles := []string{auth.RoleViewer, auth.RoleEditor, auth.RoleAdmin}
	tokens := make(map[string]string, len(roles))

	for _, role := range roles {
		_, tokens[role] = fixture.account(t, role)
	}

	get := func(t *testing.T, path, operation, role string, status int) (*httptest.ResponseRecorder, openAPIObject) {
		t.Helper()

		request := httptest.NewRequestWithContext(
			t.Context(),
			http.MethodGet,
			path,
			nil,
		)
		if role != "" {
			request.Header.Set(httplib.Authorization, "Bearer "+tokens[role])
		}

		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		require.Equal(t, status, response.Code, response.Body.String())
		require.Equal(
			t,
			"no-store",
			response.Header().Get(httplib.CacheControl),
		)
		validateOpenAPIResponse(t, "GET "+operation, response)

		var body openAPIObject

		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))

		return response, body
	}

	t.Run("Me", func(t *testing.T) {
		const path = "/api/v1/auth/me"

		for _, role := range roles {
			t.Run(role, func(t *testing.T) {
				_, body := get(t, path, path, role, http.StatusOK)
				require.Equal(t, role, body["role"])
				require.Equal(t, reportTimezone, body["report_timezone"])
				require.Nil(t, body["csrf_token"])
			})
		}
	})

	modes := []struct {
		id              uuid.UUID
		name, live, raw string
		enabled         bool
	}{
		{name: "disabled", live: `{"enabled":false,"cache_ttl_minutes":37}`},
		{name: "live", live: `{"enabled":true}`, enabled: true},
	}

	catalogItems := make([]any, 0, len(modes))

	for i := range modes {
		mode := &modes[i]

		mode.id = uuid.New()
		mode.raw = `{
			"schema_version": 2, "name": "` + mode.name + `", "title": "Metadata", "active": true,
			"evaluation": "true",
			"live": ` + mode.live + `,
			"parameters": [
				{"name":"dynamic","type":"string","options_from":{"node":"source","field":"private_field"}},
				{"name":"static","type":"string","enum":["all"]},
				{"name":"free","type":"string","pattern":"^private_pattern$"}
			],
			"nodes": [
				{"id":"z","component":"snk.report","inputs":["source"],
				 "properties":{"title":"PDF","formats":["pdf"],"layout":{"page":{"orientation":"portrait"},
				  "rows":[{"blocks":[{"id":"private_pdf_layout","type":"table","w":12,"table":"private_table"}]}]}}},
				{"id":"input","component":"src.http","properties":{"card_uuid":"https://example.test/data"}},
				{"id":"source","component":"xf.sql","inputs":["input"],"output":"private_table",
				 "properties":{"sql":"SELECT 'private_query' AS private_field"}},
				{"id":"a","component":"snk.report","inputs":["source"],
				 "properties":{"title":"HTML","formats":["html"],"layout":{"page":{"orientation":"portrait"},
				  "rows":[{"blocks":[{"id":"private_html_layout","type":"table","w":12,"table":"private_table"}]}]}}}
			],
			"x-ui": {"name": "private_editor_state"}
		}`

		_, validation, err := store.ValidateReportDSL([]byte(mode.raw))
		require.NoError(t, err)
		require.True(t, validation.Valid, "%+v", validation.Fields)

		_, err = pool.Exec(t.Context(), `
			insert into reports (id, name, dsl, active, everyone_mask)
			values ($1, $2, $3, true, 7)
		`, mode.id, mode.name, mode.raw)
		require.NoError(t, err)

		catalogItems = append(catalogItems, openAPIObject{
			"actions": openAPIObject{
				"view":   true,
				"use":    true,
				"edit":   false,
				"manage": false,
			},
			"group_names":    []any{},
			"groups_partial": false,
			"id":             mode.id.String(),
			"name":           mode.name,
			"title":          "Metadata",
			"active":         true,
			"uses_period":    true,
		})
	}

	hiddenID := uuid.New()
	_, err := pool.Exec(t.Context(), `
		insert into reports (id, name, dsl, active, everyone_mask)
		values ($1, 'hidden', '{"schema_version":2,"title":"Hidden metadata"}', true, 0)
	`, hiddenID)
	require.NoError(t, err)

	t.Run("Report", func(t *testing.T) {
		for _, mode := range modes {
			t.Run(mode.name, func(t *testing.T) {
				for _, role := range roles {
					t.Run(role, func(t *testing.T) {
						response, body := get(
							t,
							reportsPath+"/"+mode.id.String(),
							detailPath,
							role,
							http.StatusOK,
						)
						require.Equal(t, mode.id.String(), body["id"])

						if role != auth.RoleViewer {
							require.NotEmpty(
								t,
								response.Header().Get(httplib.HeaderETag),
							)

							serialized, err := json.Marshal(body["dsl"])
							require.NoError(t, err)
							require.JSONEq(t, mode.raw, string(serialized))

							return
						}

						assert.Equal(
							t,
							mode.enabled,
							body["live_enabled"],
							"live_enabled",
						)

						if mode.enabled {
							assert.InDelta(
								t,
								10,
								body["cache_ttl_minutes"],
								0,
								"cache_ttl_minutes",
							)
						} else {
							assert.NotContains(t, body, "cache_ttl_minutes")
						}

						assert.Empty(
							t,
							response.Header().Get(httplib.HeaderETag),
						)
						assert.NotContains(t, body, "dsl")
						assert.NotContains(t, body, "access")

						for _, private := range []string{
							"options_from", "layout", "pattern", "x-ui",
							"private_field", "private_table", "private_query", "private_pattern", "private_editor_state",
							"private_pdf_layout", "private_html_layout",
						} {
							assert.NotContains(
								t,
								response.Body.String(),
								private,
							)
						}

						assert.Equal(t, []any{
							openAPIObject{
								"node_id":   "z",
								"title":     "PDF",
								"formats":   []any{"pdf"},
								"dashboard": false,
							},
							openAPIObject{
								"node_id":   "a",
								"title":     "HTML",
								"formats":   []any{"html"},
								"dashboard": true,
							},
						}, body["outputs"])

						assert.Equal(t, []any{
							openAPIObject{
								"name":        "dynamic",
								"type":        "string",
								"required":    false,
								"has_options": true,
							},
							openAPIObject{
								"name":        "static",
								"type":        "string",
								"required":    false,
								"has_options": false,
								"enum":        []any{"all"},
							},
							openAPIObject{
								"name":        "free",
								"type":        "string",
								"required":    false,
								"has_options": false,
							},
						}, body["parameters"])
					})
				}
			})
		}
	})

	t.Run("Access", func(t *testing.T) {
		hiddenPath := reportsPath + "/" + hiddenID.String()
		anonymous, unauthorized := get(
			t,
			hiddenPath,
			detailPath,
			"",
			http.StatusUnauthorized,
		)
		require.Equal(t, "unauthorized", unauthorized["error"])
		require.Empty(t, anonymous.Header().Get(httplib.HeaderETag))

		response, hidden := get(
			t,
			hiddenPath,
			detailPath,
			auth.RoleViewer,
			http.StatusNotFound,
		)
		unknown, missing := get(
			t,
			reportsPath+"/"+uuid.NewString(),
			detailPath,
			auth.RoleViewer,
			http.StatusNotFound,
		)
		require.Empty(t, response.Header().Get(httplib.HeaderETag))
		require.Empty(t, unknown.Header().Get(httplib.HeaderETag))
		require.NotEmpty(t, hidden["request_id"])
		require.NotEmpty(t, missing["request_id"])
		delete(hidden, "request_id")
		delete(missing, "request_id")
		require.Equal(t, missing, hidden)
		require.Len(t, hidden, 3)
		require.Equal(t, "not_found", hidden["error"])
		require.NotEmpty(t, hidden["message"])
	})

	t.Run("Catalog", func(t *testing.T) {
		_, body := get(
			t,
			reportsPath,
			reportsPath,
			auth.RoleViewer,
			http.StatusOK,
		)
		require.Equal(
			t,
			openAPIObject{
				"items": catalogItems,
				"total": float64(len(catalogItems)),
			},
			body,
		)
	})

	t.Run("NoRuns", func(t *testing.T) {
		var count int

		require.NoError(
			t,
			pool.QueryRow(t.Context(), "select count(*) from runs").
				Scan(&count),
		)
		require.Zero(t, count)
	})
}

// TestOpenAPI_RequestLimits проверяет границы HTTP-декодирования и параметры списка.
func TestOpenAPI_RequestLimits(t *testing.T) {
	const (
		reports = "/api/v1/reports"
		runs    = "/api/v1/reports/00000000-0000-0000-0000-000000000001/runs"
		dataset = "/api/v1/datasets/00000000-0000-0000-0000-000000000001"
	)

	server := newServer()

	for _, tc := range []struct {
		name, path, operation, body, code string
		status                            int
	}{
		{"duplicate query keys", dataset + "/query", "POST " + datasetPath + "/{id}/query", `{"params":{"a":1,"a":2}}`, "invalid_json", http.StatusBadRequest},
		{"duplicate draft keys", datasetPath, "POST " + datasetPath, `{"definition":{"nodes":[],"nodes":[]}}`, "invalid_json", http.StatusBadRequest},
		{"publish body over limit", dataset + "/publish", "POST " + datasetPath + "/{id}/publish", strings.Repeat("x", 1025), "body_too_large", http.StatusRequestEntityTooLarge},
		{"missing rollback version", dataset + "/rollback", "POST " + datasetPath + "/{id}/rollback", `{}`, "invalid_version", http.StatusBadRequest},
		{"body at limit", reports, "POST " + reports, "{}" + strings.Repeat(" ", 1022), "unauthorized", http.StatusUnauthorized},
		{"body over limit", reports, "POST " + reports, "{}" + strings.Repeat(" ", 1023), "body_too_large", http.StatusRequestEntityTooLarge},
		{"duplicate keys", reports, "POST " + reports, `{"dsl":{"name":"first","name":"second"}}`, "invalid_json", http.StatusBadRequest},
		{"unknown field", reports, "POST " + reports, `{"unknown":true}`, "unknown_field", http.StatusBadRequest},
		{"unknown run mode", runs, "POST " + reports + "/{id}/runs", `{"mode":"unknown","report_revision":1}`, "bad_request", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodPost,
				tc.path,
				strings.NewReader(tc.body),
			)
			request.Header.Set(httplib.ContentType, "application/json")
			request.Header.Set(httplib.IdempotencyKey, "openapi-request-limits")

			response := httptest.NewRecorder()
			server.Router().Mux().ServeHTTP(response, request)
			require.Equal(t, tc.status, response.Code, response.Body.String())
			require.Contains(t, response.Body.String(), `"error":"`+tc.code+`"`)
			validateOpenAPIResponse(t, tc.operation, response)
		})
	}

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	call := editorContractClient(pool, nil)

	for _, tc := range []struct{ query, code string }{
		{"limit=201", "invalid_pagination"},
		{"offset=-1", "invalid_pagination"},
		{"q=" + strings.Repeat("a", 201), "invalid_query"},
		{"sort=unexpected", "unknown_filter"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			lookupSessionRole(pool, auth.RoleEditor, false)

			response := call(reports + "?" + tc.query)
			require.Equal(
				t,
				http.StatusBadRequest,
				response.Code,
				response.Body.String(),
			)
			require.Contains(t, response.Body.String(), `"error":"`+tc.code+`"`)
			validateOpenAPIResponse(t, "GET "+reports, response)
		})
	}

	require.NoError(t, pool.ExpectationsWereMet())
}

// TestOpenAPI_ViewStatus закрепляет контракт ожидания для обоих видов view.
func TestOpenAPI_ViewStatus(t *testing.T) {
	const status = "/api/v1/reports/{id}/view-status"

	c := newOpenAPIContract(t)
	op := openAPIObjectAt(c.document, "paths", status, "get")
	require.Equal(t, "getViewStatus", op["operationId"])
	require.Contains(t, op["parameters"], openAPIObject{
		"in":       "header",
		"name":     httplib.XViewWait,
		"required": true,
		"schema": openAPIObject{
			"type":      "string",
			"minLength": json.Number("1"),
		},
	})

	response := func(path, method, code string) *jsonschema.Schema {
		return c.schema(
			t,
			openAPIPointer("paths", path, method, "responses", code,
				"content", "application/json", "schema"),
		)
	}

	for path, method := range map[string]string{
		status: "get",
		"/api/v1/reports/{id}/outputs/{node_id}/view":    "post",
		"/api/v1/reports/{id}/dashboards/{node_id}/live": "post",
		"/api/v1/reports/{id}/params/{name}/options":     "get",
	} {
		schema := response(path, method, "202")
		pending := openAPIObject{"status": "refreshing"}
		require.Error(t, schema.Validate(pending), path)

		pending["wait_id"] = "opaque"
		require.NoError(t, schema.Validate(pending), path)
	}

	ready := response(status, "get", "200")
	for _, body := range []openAPIObject{
		{"status": "ready", "result_url": "/live/result"},
		{"status": "ready", "no_data": true},
		{"values": []any{"x", 1, false}},
	} {
		if body["status"] == "ready" {
			require.Error(t, ready.Validate(body))

			body["generated_at"] = "2026-12-27T09:00:00Z"
			body["cached"] = false
			body["revision"] = 1
		}

		require.NoError(t, ready.Validate(body))
	}

	require.Error(t, ready.Validate(openAPIObject{"status": "refreshing"}))

	for code, names := range map[string][]string{
		"409": {"view_failed", "view_superseded", "view_revision_changed"},
		"410": {"view_expired", "result_unavailable"},
	} {
		schema := response(status, "get", code)
		for _, name := range names {
			require.NoError(t, schema.Validate(openAPIObject{
				"code":       json.Number(code),
				"error":      name,
				"message":    name,
				"request_id": "test",
			}))
		}
	}
}

// TestOpenAPI_UserUpdate проверяет обе формы изменения учётки.
func TestOpenAPI_UserUpdate(t *testing.T) {
	schema := newOpenAPIContract(t).schema(t, openAPIPointer(
		"paths", "/api/v1/users/{user_id}", "put", "requestBody",
		"content", "application/json", "schema",
	))
	full := openAPIObject{
		"display_name": "", "email": "", "role": "viewer",
		"groups": []any{}, "permissions": []any{}, "disabled": false,
	}
	require.NoError(t, schema.Validate(full))
	delete(full, "disabled")
	require.Error(t, schema.Validate(full))

	for _, disabled := range []bool{false, true} {
		require.NoError(t, schema.Validate(openAPIObject{"disabled": disabled}))
	}

	for _, invalid := range []openAPIObject{
		{},
		{"disabled": nil},
		{"disabled": "false"},
		{"disabled": false, "email": ""},
		{"disabled": true, "role": "none"},
	} {
		require.Error(t, schema.Validate(invalid))
	}
}

// TestOpenAPI_GroupRoster проверяет обязательные поля изменения членства.
func TestOpenAPI_GroupRoster(t *testing.T) {
	contract := newOpenAPIContract(t)
	for _, name := range []string{"GroupCreate", "GroupUpdate"} {
		schema := contract.schema(
			t,
			openAPIPointer("components", "schemas", name),
		)
		change := openAPIObject{
			"user_id":  uuid.NewString(),
			"revision": 1,
			"member":   true,
		}
		body := openAPIObject{"name": "Отдел", "member_changes": []any{change}}
		require.NoError(t, schema.Validate(body))

		if name == "GroupUpdate" {
			change["member"] = false

			require.NoError(t, schema.Validate(body))
		}

		for _, key := range []string{"user_id", "revision", "member"} {
			value := change[key]
			delete(change, key)
			require.Error(t, schema.Validate(body), key)

			change[key] = value
		}
	}
}

// TestOpenAPI_GroupDescription проверяет запись описания и состав сведений для участника.
func TestOpenAPI_GroupDescription(t *testing.T) {
	contract := newOpenAPIContract(t)
	for _, name := range []string{"GroupCreate", "GroupUpdate"} {
		schema := contract.schema(
			t,
			openAPIPointer("components", "schemas", name),
		)
		require.NoError(
			t,
			schema.Validate(
				openAPIObject{"name": "Отдел", "description": "Сводки"},
			),
		)
		require.NoError(t, schema.Validate(openAPIObject{"name": "Отдел"}))
		require.Error(t, schema.Validate(openAPIObject{"description": ""}))

		for _, invalid := range []any{nil, "a\x00b"} {
			body := openAPIObject{"name": "Отдел", "description": invalid}
			require.Error(t, schema.Validate(body))
		}
	}

	schema := contract.schema(
		t,
		openAPIPointer(
			"components",
			"schemas",
			"Me",
			"properties",
			"group_details",
		),
	)
	group := openAPIObject{
		"id":          uuid.NewString(),
		"name":        "Отдел",
		"description": "",
	}
	require.NoError(t, schema.Validate([]any{group}))

	group["members"] = []any{}
	require.Error(t, schema.Validate([]any{group}))
}

func TestOpenAPI_TelegramTopic(t *testing.T) {
	contract := newOpenAPIContract(t)
	input := contract.schema(
		t,
		openAPIPointer("components", "schemas", "TelegramTopicInput"),
	)
	require.NoError(t, input.Validate(openAPIObject{"name": "Ночная смена"}))

	for _, name := range []string{"", strings.Repeat("я", 129)} {
		require.Error(t, input.Validate(openAPIObject{"name": name}))
	}

	require.Error(
		t,
		input.Validate(openAPIObject{"name": "Смена", "thread_id": 8}),
	)
}
