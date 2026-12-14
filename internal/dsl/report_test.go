package dsl_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"support_bot/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestParseDefaultsAndRawValues(t *testing.T) {
	t.Parallel()

	const (
		props = `{ "card_uuid": "url", "params": {} }`
		xui   = `{ "positions": { "source": [0, null] }, "note": "\u0430" }`
	)

	report, err := dsl.Parse([]byte(`{
		"schema_version": 2,
		"name": "sales",
		"title": "Продажи",
		"active": false,
		"evaluation": "true",
		"dedup": true,
		"nodes": [{"id":"source","component":"src.jira","properties":` + props + `},
		          {"id":"next","component":"xf.sql","inputs":["source"],"output":"Продажи за день","properties":{}}],
		"recipients": ["finance"],
		"crons": ["daily"],
		"x-ui": ` + xui + `
	}`))
	require.NoError(t, err)
	require.Equal(t, "sales", report.Name)
	require.Equal(t, "Продажи", report.Title)
	require.Equal(t, []string{"finance"}, report.Recipients)
	require.Equal(t, []string{"daily"}, report.Crons)
	require.True(t, report.UsesPeriod)
	require.Equal(t, "today", report.DefaultPeriod)
	require.Len(t, report.Nodes, 2)
	require.Equal(t, "source", report.Nodes[0].EffectiveOutput())
	require.Equal(t, "Продажи за день", report.Nodes[1].EffectiveOutput())
	require.Equal(t, jsontext.Value(props), report.Nodes[0].Properties)
	require.Equal(t, jsontext.Value(xui), report.XUI)
}

func TestParseExplicitPeriod(t *testing.T) {
	t.Parallel()

	report, err := dsl.Parse([]byte(`{
		"schema_version": 2, "default_period": "week", "uses_period": false
	}`))
	require.NoError(t, err)
	require.False(t, report.UsesPeriod)
	require.Equal(t, "week", report.DefaultPeriod)
}

func TestParseRejectsInvalidJSON(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, doc, path, code string
	}{
		{"missing version", `{"name":"old"}`, "/schema_version", "invalid_schema_version"},
		{"v1", `{"schema_version":1}`, "/schema_version", "invalid_schema_version"},
		{"legacy queries", `{"schema_version":2,"queries":[]}`, "/queries", "unknown_field"},
		{"null parameters", `{"schema_version":2,"parameters":null}`, "/parameters", "invalid_type"},
		{"unknown parameter field", `{"schema_version":2,"parameters":[{"value":1}]}`, "/parameters/0/value", "unknown_field"},
		{"unknown node field", `{"schema_version":2,"nodes":[{"x/y~z":true}]}`, "/nodes/0/x~1y~0z", "unknown_field"},
		{"duplicate node field", `{"schema_version":2,"nodes":[{"component":"a","component":"b"}]}`, "/nodes/0/component", "duplicate_field"},
		{"duplicate raw field", `{"schema_version":2,"nodes":[{"properties":{"a":1,"a":2}}]}`, "/nodes/0/properties/a", "duplicate_field"},
		{"bad uses_period", `{"schema_version":2,"uses_period":"false"}`, "/uses_period", "invalid_type"},
		{"null uses_period", `{"schema_version":2,"uses_period":null}`, "/uses_period", "invalid_type"},
		{"null node", `{"schema_version":2,"nodes":[null]}`, "/nodes/0", "invalid_type"},
		{"null input", `{"schema_version":2,"nodes":[{"inputs":[null]}]}`, "/nodes/0/inputs/0", "invalid_type"},
		{"non-object properties", `{"schema_version":2,"nodes":[{"properties":[]}]}`, "/nodes/0/properties", "invalid_type"},
		{"embedded recipient", `{"schema_version":2,"recipients":[{"name":"finance"}]}`, "/recipients/0", "invalid_type"},
		{"non-object x-ui", `{"schema_version":2,"x-ui":[]}`, "/x-ui", "invalid_type"},
		{"null root", `null`, "", "invalid_type"},
		{"trailing data", `{"schema_version":2} {}`, "", "invalid_json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := dsl.Parse([]byte(tc.doc))

			var issue dsl.FieldError

			require.ErrorAs(t, err, &issue)
			require.Equal(t, tc.path, issue.Path)
			require.Equal(t, tc.code, issue.Code)
		})
	}
}

func TestParseXUISizeLimit(t *testing.T) {
	t.Parallel()

	const (
		limit       = 256 << 10
		emptyObject = `{"text":""}`
	)

	xui := `{"text":"` + strings.Repeat("x", limit-len(emptyObject)) + `"}`

	report, err := dsl.Parse([]byte(`{"schema_version":2,"x-ui":` + xui + `}`))
	require.NoError(t, err)
	require.Len(t, report.XUI, limit)

	_, err = dsl.Parse(
		[]byte(`{"schema_version":2,"x-ui":` + xui[:len(xui)-1] + ` }` + `}`),
	)

	var issue dsl.FieldError

	require.ErrorAs(t, err, &issue)
	require.Equal(t, "/x-ui", issue.Path)
	require.Equal(t, "x_ui_too_large", issue.Code)
}
