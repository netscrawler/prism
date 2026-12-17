package http

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	openapi "support_bot/docs/lk"
	"support_bot/internal/api/http/authmw"
	"support_bot/internal/auth"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const (
	openAPIContractURL = "https://example.test/lk/openapi.json"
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
				route.Pattern == "/api/v1/lk/reports/{id}/params/{name}/options" {
				cookie["csrfToken"] = []any{}
			}

			want := []any{cookie}
			if !slices.Contains(authmw.SessionOnly, operation) {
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

	media, _, err := mime.ParseMediaType(response.Header().Get("Content-Type"))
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

// TestOpenAPI_RequestLimits проверяет границы HTTP-декодирования и параметры списка.
func TestOpenAPI_RequestLimits(t *testing.T) {
	const (
		reports = "/api/v1/lk/reports"
		runs    = "/api/v1/lk/reports/00000000-0000-0000-0000-000000000001/runs"
	)

	server := newServer()

	for _, tc := range []struct {
		name, path, operation, body, code string
		status                            int
	}{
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
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Idempotency-Key", "openapi-request-limits")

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
