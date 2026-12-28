package dsl_test

import (
	"strings"
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

const (
	ordersOutput = `{"node":"orders","table":"orders"}`
)

func TestValidateDataset(t *testing.T) {
	t.Parallel()

	const raw = `{"schema_version":2,"parameters":[{"name":"region","type":"string"}],"nodes":[` + sourceNode + `,
 {"id":"regions","component":"src.postgres","connection":"geo","properties":{"query":"select 1"}},
 {"id":"joined","component":"xf.join.cross","inputs":["orders","regions"],
 "properties":{"left_table":"orders","right_table":"regions"}},
 {"id":"unique","component":"xf.distinct","inputs":["joined"],"properties":{"table":"joined"}},
 {"id":"sales","component":"xf.sql","inputs":["unique"],"properties":{"sql":"select * from \"unique\""}},
 {"id":"lua","component":"xf.lua","inputs":["sales"],"properties":{"script":"return {}","outputs":[{"name":"Продажи по регионам"}]}}
 ],"outputs":[` + ordersOutput + `,{"node":"lua","table":"Продажи по регионам"}]}`

	dataset, result := dsl.ValidateDataset([]byte(raw), dsl.ValidationContext{})
	require.True(t, result.Valid, "%+v", result.Fields)
	require.Len(t, dataset.Parameters, 1)
	require.Len(t, dataset.Nodes, 6)
	require.Equal(
		t,
		[]dsl.DatasetOutput{
			{Node: "orders", Table: "orders"},
			{Node: "lua", Table: "Продажи по регионам"},
		},
		dataset.Outputs,
	)
}

func TestDatasetOutputs(t *testing.T) {
	t.Parallel()

	const (
		second = `,{"id":"second","component":"src.postgres","connection":"db","output":"orders","properties":{"query":"select 2"}}`
		lua    = `,{"id":"lua","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}"}}`
		cycle  = `,{"id":"a","component":"xf.sql","inputs":["a"],"properties":{"sql":"select 1"}}`
	)

	for _, tc := range []struct{ nodes, outputs, parameters, want string }{
		{sourceNode, ordersOutput, "", ""},
		{sourceNode + second, ordersOutput, "", ""},
		{sourceNode, "", "", "/outputs invalid_schema"},
		{sourceNode, `{"node":"orders","table":""}`, "", "/outputs/0/table invalid_schema"},
		{sourceNode, ordersOutput + "," + ordersOutput, "", "/outputs/1/table table_name_conflict"},
		{sourceNode, `{"node":"other","table":"orders"}`, "", "/outputs/0/node unknown_output_node"},
		{sourceNode, `{"node":"orders","table":"other"}`, "", "/outputs/0/table unknown_output_table"},
		{sourceNode + second, ordersOutput + `,{"node":"second","table":"orders"}`, "", "/outputs/1/table table_name_conflict"},
		{sourceNode + lua, `{"node":"lua","table":"orders"}`, "", "/outputs/0/table unknown_output_table"},
		{sourceNode + "," + sinkNode("orders", "orders"), ordersOutput, "", "/nodes/1/component invalid_dataset_component"},
		{sourceNode + cycle, ordersOutput, "", "/nodes/1/inputs cycle"},
		{strings.Replace(sourceNode, `"query"`, `"typo"`, 1), ordersOutput, "", "/nodes/0/properties/typo unknown_field"},
		{sourceNode, ordersOutput, `{"name":"region","type":"string","minimum":"x"}`, "/parameters/0/minimum invalid_parameter_constraint"},
		{sourceNode, ordersOutput, `{"name":"region","type":"string","options_from":{"node":"missing","field":"x"}}`, "/parameters/0/options_from/node invalid_options_node"},
	} {
		raw := `{"schema_version":2,"nodes":[` + tc.nodes + `],"outputs":[` + tc.outputs + `],"parameters":[` + tc.parameters + `]}`
		dataset, result := dsl.ValidateDataset(
			[]byte(raw),
			dsl.ValidationContext{},
		)

		if tc.want == "" {
			require.True(t, result.Valid, "%+v", result.Fields)
			require.Len(t, dataset.Outputs, 1)

			continue
		}

		require.Contains(t, fieldKeys(result.Fields), tc.want)
		require.Zero(t, dataset)
	}
}
