package tests

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/dsl"
	"prism/internal/pkg/httplib"

	"github.com/pashagolub/pgxmock/v4"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestEditorReportContracts(t *testing.T) {
	t.Parallel()

	const reportSchemaURL = "https://example.test/report-dsl-v2.schema.json"

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	log := slog.New(slog.DiscardHandler)
	call := editorContractClient(
		pool,
		handlers.NewEditorContractsHandler(nil, log),
	)

	lookupSessionRole(pool, auth.RoleEditor, false)

	schema := call("/api/v1/schema/report")
	require.Equal(t, http.StatusOK, schema.Code, schema.Body.String())
	require.Equal(
		t,
		"application/schema+json",
		schema.Header().Get(httplib.ContentType),
	)

	lookupSessionRole(pool, auth.RoleEditor, false)

	catalog := call("/api/v1/components")
	require.Equal(t, http.StatusOK, catalog.Code, catalog.Body.String())
	require.NoError(t, pool.ExpectationsWereMet())

	validateOpenAPIResponse(t, "GET /api/v1/schema/report", schema)
	checkCatalogSchemas(t, schema.Body.Bytes(), catalog.Body.Bytes())

	rawSchema, err := jsonschema.UnmarshalJSON(
		bytes.NewReader(schema.Body.Bytes()),
	)
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource(reportSchemaURL, rawSchema))

	published, err := compiler.Compile(reportSchemaURL)
	require.NoError(t, err)

	for _, group := range []struct {
		directory string
		valid     bool
	}{
		{directory: "valid", valid: true},
		{directory: "invalid", valid: false},
	} {
		pattern := filepath.Join(
			"..",
			"..",
			"..",
			"dsl",
			"testdata",
			group.directory,
			"*.json",
		)
		paths, err := filepath.Glob(pattern)
		require.NoError(t, err)
		require.NotEmpty(t, paths)

		for _, path := range paths {
			t.Run(filepath.Base(path), func(t *testing.T) {
				t.Parallel()

				raw, err := os.ReadFile(path)
				require.NoError(t, err)

				instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
				require.NoError(t, err)

				schemaErr := published.Validate(instance)
				_, result := dsl.Validate(raw, dsl.ValidationContext{})

				require.Equal(
					t,
					group.valid,
					schemaErr == nil,
					"JSON Schema: %v",
					schemaErr,
				)
				require.Equal(
					t,
					group.valid,
					result.Valid,
					"Validate: %v",
					result.Fields,
				)
			})
		}
	}
}

func checkCatalogSchemas(t *testing.T, schema, catalog []byte) {
	t.Helper()

	var report struct {
		Properties struct {
			Nodes struct {
				Items struct {
					OneOf []struct {
						Properties struct {
							Component struct {
								Name string `json:"const"`
							} `json:"component"`
							Schema json.RawMessage `json:"properties"`
						} `json:"properties"`
					} `json:"oneOf"`
				} `json:"items"`
			} `json:"nodes"`
		} `json:"properties"`
	}

	var components []struct {
		Name   string          `json:"name"`
		Schema json.RawMessage `json:"properties_schema"`
	}

	require.NoError(t, json.Unmarshal(schema, &report))
	require.NoError(t, json.Unmarshal(catalog, &components))

	nodeSchemas := make(map[string]json.RawMessage)
	for _, node := range report.Properties.Nodes.Items.OneOf {
		nodeSchemas[node.Properties.Component.Name] = node.Properties.Schema
	}

	require.NotEmpty(t, nodeSchemas)
	require.Len(t, components, len(nodeSchemas))

	for _, entry := range components {
		require.Contains(t, nodeSchemas, entry.Name)
		require.JSONEq(
			t,
			string(nodeSchemas[entry.Name]),
			string(entry.Schema),
			entry.Name,
		)
		delete(nodeSchemas, entry.Name)
	}
}
