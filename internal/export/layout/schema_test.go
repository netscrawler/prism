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

func TestValidReportFixtures(t *testing.T) {
	dir := os.DirFS("testdata/valid")
	fixtures, err := fs.Glob(dir, "*.json")
	require.NoError(t, err)
	require.NotEmpty(t, fixtures)

	for _, file := range fixtures {
		t.Run(file, func(t *testing.T) {
			data, err := fs.ReadFile(dir, file)
			require.NoError(t, err)
			require.NoError(t, ValidateJSON(data))
		})
	}
}

func TestInvalidReportFixtures(t *testing.T) {
	const block = "/layout/rows/0/blocks/0"

	wantLocations := map[string]string{
		"unknown-block":         block + "/type",
		"unknown-chart":         block + "/kind",
		"unknown-field":         block + "/colour",
		"escaped-unknown-field": block + "/a~0~1b",
		"width-zero":            block + "/w",
		"width-thirteen":        block + "/w",
		"row-too-wide":          "/layout/rows/0/blocks",
		"tab-row-too-wide":      "/layout/tabs/0/rows/0/blocks",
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
		"non-full-heading":      block + "/w",
		"non-integer-encoding":  "decode snk.report model",
	}

	dir := os.DirFS("testdata/invalid")
	fixtures, err := fs.Glob(dir, "*.json")
	require.NoError(t, err)
	require.Len(t, fixtures, len(wantLocations))

	for _, file := range fixtures {
		name := strings.TrimSuffix(file, filepath.Ext(file))
		t.Run(name, func(t *testing.T) {
			location, found := wantLocations[name]
			require.True(t, found)

			data, err := fs.ReadFile(dir, file)
			require.NoError(t, err)
			require.ErrorContains(t, ValidateJSON(data), location)
		})
	}
}

func TestJSONSchemaDeterministic(t *testing.T) {
	first := JSONSchema()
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
	const resource = "urn:support-bot:embedded-report"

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
