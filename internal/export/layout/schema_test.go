package layout

import (
	"bytes"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestReportFixtureValidation(t *testing.T) {
	const block = "/layout/rows/0/blocks/0"

	schema := compileFixtureSchema(t)
	invalid := map[string]string{
		"unknown-block":         block + "/type",
		"unknown-chart":         block + "/kind",
		"unknown-field":         block + "/colour",
		"escaped-unknown-field": block + "/a~0~1b",
		"width-zero":            block + "/w",
		"width-thirteen":        block + "/w",
		"tabs-and-rows":         "/layout",
		"no-tab-or-rows":        "/layout",
		"duplicate-format":      "/formats",
		"unknown-format":        "/formats/0",
		"unknown-color":         block + "/series/0/color",
		"javascript-url":        block + "/on_click/url",
		"url-without-host":      block + "/on_click/url",
		"mixed-actions":         block + "/on_click/param",
		"wrong-chart-field":     block + "/value",
		"mixed-series":          block + "/split_by",
		"wrong-series-field":    block + "/series/0/axis",
		"height-overflow":       block + "/height_px",
	}
	invalidServer := map[string]string{
		"row-too-wide":         "/layout/rows/0/blocks",
		"tab-row-too-wide":     "/layout/tabs/0/rows/0/blocks",
		"non-integer-encoding": "decode snk.report model",
	}

	for _, tt := range []struct {
		dir              string
		serverOnly       bool
		invalidLocations map[string]string
	}{
		{dir: "valid"},
		{dir: "invalid", invalidLocations: invalid},
		{dir: "invalid-server", serverOnly: true, invalidLocations: invalidServer},
	} {
		t.Run(tt.dir, func(t *testing.T) {
			dir := os.DirFS(filepath.Join("testdata", tt.dir))
			fixtures, err := fs.Glob(dir, "*.json")
			require.NoError(t, err)
			require.NotEmpty(t, fixtures)

			if tt.invalidLocations != nil {
				require.Len(t, fixtures, len(tt.invalidLocations))
			}

			for _, file := range fixtures {
				name := strings.TrimSuffix(file, filepath.Ext(file))
				t.Run(name, func(t *testing.T) {
					data, err := fs.ReadFile(dir, file)
					require.NoError(t, err)

					doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
					require.NoError(t, err)

					schemaErr := schema.Validate(doc)
					require.Equal(
						t,
						tt.invalidLocations != nil && !tt.serverOnly,
						schemaErr != nil,
						"%v",
						schemaErr,
					)

					issues := Validate(data, nil)
					hasStructuralError := slices.ContainsFunc(
						issues,
						func(issue FieldError) bool {
							return issue.Code == "schema"
						},
					)
					require.Equal(
						t,
						schemaErr != nil || tt.serverOnly,
						hasStructuralError,
						"%v",
						issues,
					)

					if tt.invalidLocations == nil {
						require.NoError(t, ValidateJSON(data))

						return
					}

					location, found := tt.invalidLocations[name]
					require.True(t, found)
					require.ErrorContains(t, ValidateJSON(data), location)
				})
			}
		})
	}
}

func TestChartFormats(t *testing.T) {
	const report = `{
		"title":"Отчёт","formats":["html"],
		"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{
			"id":"chart","w":12,"type":"chart","table":"data","kind":"line","x":"day",
			"series":[{"field":"rate"}],"formats": FORMATS
		}]}]}
	}`

	for _, test := range []struct {
		name    string
		formats string
		path    string
	}{
		{"percent", `{"rate":{"format":"percent","decimals":1}}`, ""},
		{"unknown column", `{"a~/b":{"format":"percent"}}`, "/a~0~1b"},
		{"invalid code", `{"rate":{"format":"percent","decimals":254}}`, "/rate/format"},
		{"invalid setting", `{"rate":{"digits":1}}`, "/rate/digits"},
	} {
		t.Run(test.name, func(t *testing.T) {
			issues := Validate(
				[]byte(strings.Replace(report, "FORMATS", test.formats, 1)),
				[]string{"data"},
			)
			if test.path == "" {
				require.Empty(t, issues)

				return
			}

			require.True(
				t,
				slices.ContainsFunc(issues, func(issue FieldError) bool {
					return issue.Path == "/layout/rows/0/blocks/0/formats"+test.path
				}),
				"%+v",
				issues,
			)
		})
	}
}

func compileFixtureSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()

	const resource = "urn:prism:fixture-report"

	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(JSONSchema()))
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource(resource, doc))

	schema, err := compiler.Compile(resource)
	require.NoError(t, err)

	return schema
}

func TestJSONSchemaDeterministic(t *testing.T) {
	first := JSONSchema()
	require.Contains(t, string(first), `"$id":"urn:prism:snk-report"`)
	require.Contains(
		t,
		string(first),
		"https://json-schema.org/draft/2020-12/schema",
	)

	for range 10 {
		require.Equal(t, first, JSONSchema())
	}
}

func TestJSONSchemaCanBeEmbedded(t *testing.T) {
	const resource = "urn:prism:embedded-report"

	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(JSONSchema()))
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource(resource, map[string]any{
		"properties": map[string]any{"node": doc},
	}))

	schema, err := compiler.Compile(resource)
	require.NoError(t, err)

	data, err := os.ReadFile("testdata/valid/charts.json")
	require.NoError(t, err)

	report, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	require.NoError(t, err)
	require.NoError(t, schema.Validate(map[string]any{"node": report}))
}

func TestModelFieldsMatchSchema(t *testing.T) {
	report := reportSchema()

	defs, found := report["$defs"].(map[string]Schema)
	require.True(t, found)

	for name, tt := range map[string]struct {
		model  any
		schema Schema
	}{
		"report":     {Report{}, report},
		"layout":     {Layout{}, defs["layout"]},
		"page":       {Page{}, defs["page"]},
		"tab":        {Tab{}, defs["tab"]},
		"row":        {Row{}, defs["row"]},
		"block":      {Block{}, defs["block"]},
		"column":     {Column{}, defs["column"]},
		"sort":       {Sort{}, defs["sort"]},
		"condition":  {Condition{}, defs["condition"]},
		"colorScale": {ColorScale{}, defs["colorScale"]},
		"miniBar":    {MiniBar{}, defs["miniBar"]},
		"series":     {Series{}, defs["comboSeries"]},
		"threshold":  {Threshold{}, defs["threshold"]},
		"spark":      {Spark{}, defs["spark"]},
		"onClick":    {OnClick{}, defs["onClick"]},
	} {
		t.Run(name, func(t *testing.T) {
			want := modelFields(reflect.TypeOf(tt.model))
			require.NotEmpty(t, want)
			require.ElementsMatch(
				t,
				want,
				slices.Collect(maps.Keys(schemaFields(tt.schema))),
			)
		})
	}
}

func modelFields(model reflect.Type) []string {
	var names []string

	for field := range model.Fields() {
		if field.Anonymous {
			names = append(names, modelFields(field.Type)...)

			continue
		}

		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}

	return names
}

func schemaFields(schema Schema) map[string]Schema {
	fields, _ := schema["properties"].(map[string]Schema)
	merged := make(map[string]Schema)
	maps.Copy(merged, fields)

	whenMatched, _ := schema["then"].(Schema)
	if whenMatched != nil {
		maps.Copy(merged, schemaFields(whenMatched))
	}

	alternatives, _ := schema["oneOf"].([]Schema)
	for _, alternative := range alternatives {
		maps.Copy(merged, schemaFields(alternative))
	}

	return merged
}

func TestValueFormatSchema(t *testing.T) {
	schema := compileFixtureSchema(t)
	for _, tt := range []struct {
		options string
		invalid string
	}{
		{options: `"scale":0.001`},
		{options: `"scale":0.000001`},
		{options: `"scale":1`},
		{options: `"scale":0.5`, invalid: "/scale"},
		{options: `"scale":100`, invalid: "/scale"},
		{options: `"format":"percent","scale":100`},
		{options: `"format":"number","scale":100`, invalid: "/scale"},
		{options: `"format":"date","date_style":"long"`},
		{options: `"date_style":"iso"`, invalid: "/date_style"},
		{options: `"decimals":1000000000`, invalid: "/decimals"},
	} {
		t.Run(tt.options, func(t *testing.T) {
			for _, block := range []string{
				`{"id":"metric","type":"metric","w":12,"table":"t","field":"f",` +
					tt.options + "}",
				`{"id":"table","type":"table","w":12,"table":"t","columns":[{"field":"f",` +
					tt.options + "}]}",
			} {
				data := `{"title":"Test","formats":["html"],"layout":{` +
					`"page":{"orientation":"portrait"},"rows":[{"blocks":[` + block + `]}]}}`
				doc, err := jsonschema.UnmarshalJSON(strings.NewReader(data))
				require.NoError(t, err)

				err = schema.Validate(doc)
				if tt.invalid == "" {
					require.NoError(t, err)
				} else {
					require.ErrorContains(t, err, tt.invalid)
				}
			}
		})
	}
}

func TestValueFormatCodeLength(t *testing.T) {
	data := `{"title":"Test","formats":["html"],"layout":{` +
		`"page":{"orientation":"portrait"},"rows":[{"blocks":[` +
		`{"id":"metric","type":"metric","w":6,"table":"t","field":"f",` +
		`"format":"number","decimals":130,"suffix":"` + strings.Repeat("ё", 120) + `"},` +
		`{"id":"table","type":"table","w":6,"table":"t","columns":[` +
		`{"field":"f","prefix":"` + strings.Repeat("x", 240) + `"}]}]}]}}`
	require.ErrorContains(
		t,
		ValidateJSON([]byte(data)),
		"/layout/rows/0/blocks/0/format",
	)
	require.ErrorContains(
		t,
		ValidateJSON([]byte(data)),
		"/layout/rows/0/blocks/1/columns/0/format",
	)
}
