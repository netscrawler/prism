package dsl_test

import (
	"bytes"
	"embed"
	"io/fs"
	"testing"

	"prism/internal/dsl"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

//go:embed testdata/*/*.json
var reportExamples embed.FS

func TestPublishedSchemaMatchesValidatorOnReportExamples(t *testing.T) {
	t.Parallel()

	const url = "https://example.test/report-dsl-v2.schema.json"

	data := dsl.JSONSchema()
	require.Contains(t, string(data), `"$id":"urn:prism:report-dsl-v2"`)

	schema, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource(url, schema))

	published, err := compiler.Compile(url)
	require.NoError(t, err)

	for _, examples := range []struct {
		directory string
		valid     bool
	}{
		{directory: "valid", valid: true},
		{directory: "invalid", valid: false},
	} {
		paths, err := fs.Glob(
			reportExamples,
			"testdata/"+examples.directory+"/*.json",
		)
		require.NoError(t, err)
		require.NotEmpty(t, paths)

		for _, path := range paths {
			t.Run(path, func(t *testing.T) {
				t.Parallel()

				raw, err := reportExamples.ReadFile(path)
				require.NoError(t, err)

				instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
				require.NoError(t, err)

				schemaErr := published.Validate(instance)
				report, result := dsl.Validate(raw, dsl.ValidationContext{})

				if examples.valid {
					parsed, parseErr := dsl.Parse(raw)
					require.NoError(t, parseErr)
					require.Equal(t, parsed, report)
				} else {
					require.Zero(t, report)
				}

				require.Equal(
					t,
					examples.valid,
					schemaErr == nil,
					"JSON Schema: %v",
					schemaErr,
				)
				require.Equal(
					t,
					examples.valid,
					result.Valid,
					"Validate: %v",
					result.Fields,
				)
			})
		}
	}
}
