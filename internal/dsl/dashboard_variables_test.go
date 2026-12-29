package dsl_test

import (
	"strings"
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

const (
	variablesDoc = `{"schema_version":2,"nodes":[` + sourceNode + `],"panels":[{"id":"a"},{"id":"b"},{"id":"c"},{"id":"d"}],
"items":[{"panel":"a"}],"tabs":[{"id":"t","items":[{"panel":"b"},{"group":{"id":"g","panels":["c","d"]}}]}],
"variables":[
{"id":"city","type":"multi","column":"city","scope":"tab","target":"t","exclude":["c"],
 "source":{"scope":"shared","node":"orders","table":"orders"},"option_column":"city","depends_on":{"region":"region"}},
{"id":"region","type":"single","column":"region","scope":"dashboard","options":["east","west"]},
{"id":"price","type":"number","column":"price","scope":"group","target":"g"},
{"id":"label","type":"text","column":"label","scope":"panel","target":"c"}]}`
)

func TestDashboardVariables(t *testing.T) {
	t.Parallel()

	d, res := dsl.ValidateDashboard(
		[]byte(variablesDoc),
		dsl.ValidationContext{},
	)
	require.True(t, res.Valid, "%+v", res.Fields)

	order, issues := d.VariableOrder()
	require.Empty(t, issues)
	require.Equal(t, []int{1, 0, 2, 3}, order)

	for i, want := range [][]string{{"b", "d"}, {"a", "b", "c", "d"}, {"c", "d"}, {"c"}} {
		require.Equal(t, want, d.VariablePanels(d.Variables[i]))
	}
}

func TestInvalidDashboardVariables(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ before, after, want string }{
		{`"id":"region"`, `"id":"city"`, "/variables/1/id duplicate_id"},
		{`"target":"t"`, `"target":"g"`, "/variables/0/target invalid_scope"},
		{`"target":"g"`, `"target":"a"`, "/variables/2/target invalid_scope"},
		{`,"target":"c"`, "", "/variables/3/target invalid_scope"},
		{`"exclude":["c"]`, `"exclude":["a"]`, "/variables/0/exclude/0 unknown_panel"},
		{`"exclude":["c"]`, `"exclude":["missing"]`, "/variables/0/exclude/0 unknown_panel"},
		{`"node":"orders"`, `"node":"missing"`, "/variables/0/source/node unknown_output_node"},
		{`"table":"orders"`, `"table":"missing"`, "/variables/0/source/table unknown_output_table"},
		{`"scope":"shared"`, `"scope":"local"`, "/variables/0/source/scope invalid_schema"},
		{`,"option_column":"city"`, "", "/variables/0/option_column invalid_options"},
		{`,"options":["east","west"]`, "", "/variables/1/options invalid_options"},
		{`"region":"region"`, `"x":"region"`, "/variables/0/depends_on/x unknown_variable"},
		{`"region":"region"`, `"city":"region"`, "/variables/0/depends_on/city cycle"},
		{`"options":["east","west"]`, `"source":{"scope":"shared","node":"orders","table":"orders"},"option_column":"region","depends_on":{"city":"city"}`, "/variables/1/depends_on/city cycle"},
	} {
		raw := strings.Replace(variablesDoc, tc.before, tc.after, 1)
		d, res := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		require.Contains(t, fieldKeys(res.Fields), tc.want)
		require.Zero(t, d)
	}
}
