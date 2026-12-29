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
	require.Nil(t, dataset.Cache)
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

func TestDatasetSource(t *testing.T) {
	t.Parallel()

	const (
		node = `{"id":"orders","component":"src.dataset","properties":{"dataset_id":"45bbef42-4edf-443e-8ec4-c9ad41ce0332","table":"sales","version":1,"references":{"p":"foo"},"constants":{"n":3}}}`
		raw  = `{"schema_version":2,"nodes":[` + node + `],"outputs":[{"node":"orders","table":"orders","columns":[{"name":"id","type":"integer"}]}]}`
	)

	d, result := dsl.ValidateDataset([]byte(raw), dsl.ValidationContext{})
	require.True(t, result.Valid, "%+v", result.Fields)
	require.Equal(t, "id", d.Outputs[0].Columns[0].Name)

	report := reportDocument(node, sinkNode("orders", "orders"))

	_, result = dsl.Validate(report, dsl.ValidationContext{})
	require.True(t, result.Valid, "%+v", result.Fields)

	for _, change := range [][2]string{
		{`"version":1`, `"version":0`},
		{`"version":1`, `"extra":1`},
		{`"id":"orders"`, `"id":"orders","connection":"pg"`},
		{`"id":"orders"`, `"id":"orders","inputs":["orders"]`},
		{`45bbef42`, `broken`},
		{`"type":"integer"`, `"type":""`},
		{`"type":"integer"`, `"type":"bogus"`},
	} {
		_, result = dsl.ValidateDataset(
			[]byte(strings.Replace(raw, change[0], change[1], 1)),
			dsl.ValidationContext{},
		)
		require.False(t, result.Valid, change[1])

		if strings.Contains(node, change[0]) {
			_, result = dsl.Validate(
				[]byte(
					strings.Replace(string(report), change[0], change[1], 1),
				),
				dsl.ValidationContext{},
			)
			require.False(t, result.Valid, change[1])
		}
	}
}

func TestDatasetCache(t *testing.T) {
	t.Parallel()

	const prefix = `{"schema_version":2,"nodes":[` + sourceNode + `],"outputs":[` + ordersOutput + `],"cache":`

	for _, tc := range []struct {
		raw  string
		want *dsl.DatasetCache
	}{
		{`{"ttl_seconds":1}`, &dsl.DatasetCache{TTLSeconds: 1}},
		{`{"ttl_seconds":60,"on_error":"block"}`, &dsl.DatasetCache{TTLSeconds: 60, OnError: "block"}},
		{`{"ttl_seconds":60,"on_error":"last_success","max_age_seconds":61}`, &dsl.DatasetCache{TTLSeconds: 60, OnError: "last_success", MaxAgeSeconds: 61}},
		{`{}`, nil},
		{`{"ttl_seconds":0}`, nil},
		{`{"ttl_seconds":1.5}`, nil},
		{`{"ttl_seconds":2147483648}`, nil},
		{`{"ttl_seconds":60,"on_error":"other"}`, nil},
		{`{"ttl_seconds":60,"max_age_seconds":61}`, nil},
		{`{"ttl_seconds":60,"on_error":"last_success"}`, nil},
		{`{"ttl_seconds":60,"on_error":"last_success","max_age_seconds":60}`, nil},
		{`{"ttl_seconds":60,"on_error":"last_success","max_age_seconds":2147483648}`, nil},
	} {
		d, result := dsl.ValidateDataset(
			[]byte(prefix+tc.raw+"}"),
			dsl.ValidationContext{},
		)
		require.Equal(t, tc.want != nil, result.Valid, tc.raw)
		require.Equal(t, tc.want, d.Cache, tc.raw)
	}
}

func TestDatasetMaterialization(t *testing.T) {
	t.Parallel()

	const (
		prefix     = `{"schema_version":2,"nodes":[` + sourceNode + `],"outputs":[` + ordersOutput + `],"parameters":[{"name":"n","type":"integer","minimum":1,"default":1}],"materialization":{`
		dictionary = `"dictionary":{"rows":[{"code":3}],"columns":{"n":"code"}}`
		dataset    = `"dataset":{"dataset_id":"45bbef42-4edf-443e-8ec4-c9ad41ce0332","table":"orders","version":1,"columns":{"n":"code"}}`
	)

	for _, raw := range []string{
		`"combinations":[{},{"n":1}],"cron":"30 7 * * *"`,
		dictionary + `,"on_error":"last_success","max_age_seconds":1`,
		dataset,
	} {
		d, result := dsl.ValidateDataset(
			[]byte(prefix+raw+"}}"),
			dsl.ValidationContext{},
		)
		require.True(t, result.Valid, "%s: %+v", raw, result.Fields)

		if d.Materialization.Dictionary != nil {
			require.Equal(
				t,
				"3",
				string(d.Materialization.StaticCombinations()[0]["n"]),
			)
		}
	}

	for _, raw := range []string{
		"", dictionary + "," + dataset, `"combinations":[]`, `"combinations":[{"n":0}]`,
		`"combinations":[{}]},"cache":{"ttl_seconds":1`,
		dictionary + `,"cron":"0 0 31 2 *"`, dictionary + `,"cron":""`, dictionary + `,"on_error":"last_success"`, dictionary + `,"max_age_seconds":2`,
		strings.Replace(dictionary, "code", "other", 1), strings.Replace(dictionary, "3", "0", 1),
		strings.Replace(dataset, `"n"`, `"other"`, 1),
	} {
		_, result := dsl.ValidateDataset(
			[]byte(prefix+raw+"}}"),
			dsl.ValidationContext{},
		)
		require.False(t, result.Valid, raw)
	}
}

func TestDatasetIncremental(t *testing.T) {
	t.Parallel()

	const raw = `{"schema_version":2,"parameters":[{"name":"n","type":"integer"}],
 "nodes":[` + sourceNode + `,{"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select * from orders"}}],
 "outputs":[{"node":"orders","table":"orders","columns":[{"name":"id","type":"integer"},{"name":"updated","type":"date"}]},
 {"node":"sales","table":"sales","columns":[{"name":"day","type":"date"}]}],
 "materialization":{"combinations":[{}],"incremental":{"orders":{"mode":"upsert","key":"id","cursor":"updated"},"sales":{"mode":"append","cursor":"day"}}}}`

	for _, kind := range []string{"integer", "date", "datetime"} {
		input := strings.ReplaceAll(raw, `"date"`, `"`+kind+`"`)
		d, result := dsl.ValidateDataset([]byte(input), dsl.ValidationContext{})
		require.True(t, result.Valid, "%+v", result.Fields)

		decls, err := d.ExecutionParameters()
		require.NoError(t, err)
		require.Len(t, d.Parameters, 1)
		require.Len(t, decls, 2)
		require.Equal(t, d.Parameters[0], decls[0])
		require.Equal(t, "last_value", decls[1].Name)
		require.Equal(t, kind, string(decls[1].Type))
	}

	for _, change := range [][2]string{
		{`"append"`, `"unknown"`},
		{`"append"`, `"upsert"`},
		{`"upsert"`, `"append"`},
		{`"orders":{`, `"other":{`},
		{`"key":"id"`, `"key":"other"`},
		{`"cursor":"day"`, `"cursor":"other"`},
		{`"date"`, `"string"`},
		{`"date"`, `"datetime"`},
		{`"n"`, `"last_value"`},
		{`"n"`, `"LAST_VALUE"`},
		{`[{}]`, `[{"last_value":1}]`},
	} {
		input := strings.Replace(raw, change[0], change[1], 1)
		_, result := dsl.ValidateDataset([]byte(input), dsl.ValidationContext{})
		require.False(t, result.Valid, input)
	}
}

func TestDatasetStorage(t *testing.T) {
	t.Parallel()

	const prefix = `{"schema_version":2,"nodes":[` + sourceNode + `],"outputs":[` + ordersOutput + `],"storage_connection":`

	for _, tc := range []struct {
		config string
		valid  bool
	}{
		{`"warehouse","cache":{"ttl_seconds":1}`, true},
		{`"warehouse","materialization":{"combinations":[{}]}`, true},
		{`"warehouse"`, false},
		{`"","cache":{"ttl_seconds":1}`, false},
	} {
		d, result := dsl.ValidateDataset(
			[]byte(prefix+tc.config+"}"),
			dsl.ValidationContext{},
		)
		require.Equal(
			t,
			tc.valid,
			result.Valid,
			"%s: %+v",
			tc.config,
			result.Fields,
		)

		if tc.valid {
			require.Equal(t, "warehouse", d.StorageConnection)
		}
	}
}

func TestDatasetStorageColumn(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"ctid", "_prism_row", strings.Repeat("я", 32)} {
		raw := `{"schema_version":2,"storage_connection":"pg","cache":{"ttl_seconds":1},"nodes":[` + sourceNode + `],"outputs":[{"node":"orders","table":"orders","columns":[{"name":"` + name + `","type":"integer"}]}]}`
		_, result := dsl.ValidateDataset([]byte(raw), dsl.ValidationContext{})
		require.False(t, result.Valid, name)
	}
}

func TestDatasetRetention(t *testing.T) {
	t.Parallel()

	const (
		prefix = `{"schema_version":2,"nodes":[` + sourceNode + `],"outputs":[` + ordersOutput + `]`
		cache  = `,"cache":{"ttl_seconds":1}`
	)

	for _, tc := range []struct {
		config string
		valid  bool
	}{
		{cache, true},
		{cache + `,"retention":{"max_versions":1}`, true},
		{cache + `,"retention":{"max_age_seconds":60}`, true},
		{`,"materialization":{"combinations":[{}]},"retention":{"max_versions":2,"max_age_seconds":60}`, true},
		{`,"retention":{"max_versions":1}`, false},
		{cache + `,"retention":{}`, false},
		{cache + `,"retention":{"max_versions":0,"max_age_seconds":1}`, false},
		{cache + `,"retention":{"max_age_seconds":-1}`, false},
		{cache + `,"retention":{"max_versions":2147483648}`, false},
	} {
		_, result := dsl.ValidateDataset(
			[]byte(prefix+tc.config+"}"),
			dsl.ValidationContext{},
		)
		require.Equal(
			t,
			tc.valid,
			result.Valid,
			"%s: %+v",
			tc.config,
			result.Fields,
		)
	}
}
