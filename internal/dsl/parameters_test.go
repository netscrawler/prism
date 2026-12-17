package dsl_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"support_bot/internal/dsl"
	"support_bot/internal/params"

	"github.com/stretchr/testify/require"
)

func TestValidateParameters(t *testing.T) {
	t.Parallel()

	report := strings.TrimSuffix(
		string(reportDocument(sourceNode, sinkNode("orders", "orders"))), "}",
	)

	for _, tc := range []struct {
		name       string
		parameters string
		want       []string
	}{
		{
			name:       "reserved period_from",
			parameters: `[{"name":"period_from","type":"date"}]`,
			want:       []string{"/parameters/0/name reserved_parameter_name"},
		},
		{
			name:       "reserved period_to",
			parameters: `[{"name":"period_to","type":"datetime"}]`,
			want:       []string{"/parameters/0/name reserved_parameter_name"},
		},
		{
			name:       "invalid name",
			parameters: `[{"name":"Bad-name","type":"string"}]`,
			want:       []string{"/parameters/0/name invalid_schema"},
		},
		{
			name:       "duplicate name",
			parameters: `[{"name":"day","type":"date"},{"name":"day","type":"datetime"}]`,
			want:       []string{"/parameters/1/name duplicate_parameter_name"},
		},
		{
			name:       "unsupported secret type",
			parameters: `[{"name":"token","type":"secret"}]`,
			want:       []string{"/parameters/0/type invalid_schema"},
		},
		{
			name:       "pattern on integer",
			parameters: `[{"name":"limit","type":"integer","pattern":""}]`,
			want:       []string{"/parameters/0/pattern invalid_parameter_constraint"},
		},
		{
			name:       "invalid RE2 pattern without default",
			parameters: `[{"name":"region","type":"string","pattern":"(?=msk)"}]`,
			want:       []string{"/parameters/0/pattern param_pattern"},
		},
		{
			name:       "enum on boolean",
			parameters: `[{"name":"enabled","type":"boolean","enum":["yes"]}]`,
			want:       []string{"/parameters/0/enum invalid_parameter_constraint"},
		},
		{
			name:       "wrong enum element type",
			parameters: `[{"name":"count","type":"integer","enum":[1,"two"]}]`,
			want:       []string{"/parameters/0/enum/1 param_type"},
		},
		{
			name:       "enum and options from",
			parameters: `[{"name":"region","type":"string","enum":["msk"],"options_from":{"node":"orders","field":"city"}}]`,
			want:       []string{"/parameters/0/options_from parameter_options_conflict"},
		},
		{
			name:       "missing options field",
			parameters: `[{"name":"region","type":"string","options_from":{"node":"orders"}}]`,
			want:       []string{"/parameters/0/options_from/field required_field"},
		},
		{
			name:       "single options table is implicit",
			parameters: `[{"name":"region","type":"string","options_from":{"node":"orders","field":"city"}}]`,
		},
		{
			name:       "unknown options node",
			parameters: `[{"name":"region","type":"string","options_from":{"node":"missing","field":"city"}}]`,
			want:       []string{"/parameters/0/options_from/node invalid_options_node"},
		},
		{
			name:       "enum rejects default",
			parameters: `[{"name":"region","type":"string","enum":["msk","spb"],"default":"nsk"}]`,
			want:       []string{"/parameters/0/default param_enum"},
		},
		{
			name:       "default type mismatch",
			parameters: `[{"name":"region","type":"string","default":10}]`,
			want:       []string{"/parameters/0/default param_type"},
		},
		{
			name:       "bound on string",
			parameters: `[{"name":"region","type":"string","minimum":"msk"}]`,
			want:       []string{"/parameters/0/minimum invalid_parameter_constraint"},
		},
		{
			name:       "wrong minimum type",
			parameters: `[{"name":"limit","type":"integer","minimum":"1"}]`,
			want:       []string{"/parameters/0/minimum param_type"},
		},
		{
			name:       "inverted integer bounds retain precision",
			parameters: `[{"name":"limit","type":"integer","minimum":9223372036854775807,"maximum":9223372036854775806}]`,
			want:       []string{"/parameters/0/maximum param_range"},
		},
		{
			name:       "invalid date bound",
			parameters: `[{"name":"day","type":"date","maximum":"2026-02-29"}]`,
			want:       []string{"/parameters/0/maximum param_type"},
		},
		{
			name:       "date default outside bounds",
			parameters: `[{"name":"day","type":"date","minimum":"2026-01-01","default":"2025-12-31"}]`,
			want:       []string{"/parameters/0/default param_range"},
		},
		{
			name:       "empty pattern on string",
			parameters: `[{"name":"region","type":"string","pattern":"","default":"msk"}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			raw := []byte(report + `,"parameters":` + tc.parameters + `}`)
			_, result := dsl.Validate(raw, dsl.ValidationContext{})

			require.Equal(
				t,
				len(tc.want) == 0,
				result.Valid,
				"%+v",
				result.Fields,
			)
			require.ElementsMatch(t, tc.want, fieldKeys(result.Fields))
		})
	}
}

func TestValidateOptionTable(t *testing.T) {
	t.Parallel()

	const transform = `{
		"id":"cities","component":"xf.lua","inputs":["orders"],
		"properties":{"script_name":"cities","outputs":[{"name":"selected"},{"name":"others"}]}
	}`

	report := strings.TrimSuffix(string(reportDocument(
		sourceNode, transform, sinkNode("cities", "selected"),
	)), "}")

	for _, tc := range []struct {
		table string
		want  []string
	}{
		{table: "", want: []string{"/parameters/0/options_from/table required_field"}},
		{table: `,"table":"unknown"`, want: []string{"/parameters/0/options_from/table unknown_options_table"}},
		{table: `,"table":"selected"`},
	} {
		raw := []byte(report + `,"parameters":[{"name":"region","type":"string",
			"options_from":{"node":"cities","field":"city"` + tc.table + `}}]}`)
		_, result := dsl.Validate(raw, dsl.ValidationContext{})
		require.ElementsMatch(t, tc.want, fieldKeys(result.Fields))
	}
}

func TestParseParameterDeclaration(t *testing.T) {
	t.Parallel()

	const declarations = `[{
		"name":"region","title":"Регион","description":"Регион продаж",
		"type":"string","required":true,"default":"","pattern":"",
		"options_from":{"node":"orders","table":"orders","field":"city"}
	},{"name":"city","type":"string","enum":[]}]`

	report, err := dsl.Parse(
		[]byte(`{"schema_version":2,"parameters":` + declarations + `}`),
	)
	require.NoError(t, err)
	require.Len(t, report.Parameters, 2)

	decl := report.Parameters[0]
	require.Equal(t, "region", decl.Name)
	require.Equal(t, "Регион", decl.Title)
	require.Equal(t, "Регион продаж", decl.Description)
	require.Equal(t, params.TypeString, decl.Type)
	require.True(t, decl.Required)
	require.JSONEq(t, `""`, string(decl.Default))
	require.Equal(t, new(""), decl.Pattern)
	require.Equal(
		t,
		&params.OptionsFrom{Node: "orders", Table: "orders", Field: "city"},
		decl.OptionsFrom,
	)

	encoded, err := json.Marshal(report.Parameters)
	require.NoError(t, err)
	require.JSONEq(t, declarations, string(encoded))
}
