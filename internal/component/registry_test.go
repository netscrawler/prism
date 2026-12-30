package component_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"prism/internal/component"
	"prism/internal/connection"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
)

func TestRegistry(t *testing.T) {
	t.Parallel()

	definitions := component.All()
	require.Len(t, definitions, 98)

	seen := make(map[string]bool)
	for _, def := range definitions {
		require.Regexp(t, `^[a-z0-9_]+\.[a-z0-9_.]+$`, def.Name)
		require.LessOrEqual(t, len(def.Name), 64)
		require.NotContains(t, seen, def.Name)
		require.NotEmpty(t, def.Title)
		require.NotEmpty(t, def.Description)

		seen[def.Name] = true

		compileSchema(t, def)
	}

	grafana, ok := component.Lookup("src.grafana_alerts")
	require.True(t, ok)
	require.Equal(
		t,
		[]connection.Kind{connection.Grafana},
		grafana.Connection.Kinds,
	)

	grafana.Connection.Kinds[0] = connection.Jira

	grafana, _ = component.Lookup("src.grafana_alerts")
	require.Equal(
		t,
		[]connection.Kind{connection.Grafana},
		grafana.Connection.Kinds,
	)
}

func TestConnectionRule(t *testing.T) {
	t.Parallel()

	postgres, ok := component.Lookup("src.postgres")
	require.True(t, ok)
	require.True(t, postgres.Connection.Required)
	require.Nil(t, postgres.Connection.ValidateKind(connection.Postgres))

	issue := postgres.Connection.ValidateKind(connection.Zabbix)
	require.NotNil(t, issue)
	require.Equal(t, "/connection", issue.Path)
	require.Equal(t, "connection_kind_mismatch", issue.Code)

	jira, ok := component.Lookup("src.jira")
	require.True(t, ok)
	require.Equal(t, connection.DefaultName, jira.Connection.Resolve(""))
	require.Equal(t, "custom", jira.Connection.Resolve("custom"))
}

func TestLuaScriptChoice(t *testing.T) {
	t.Parallel()

	lua, ok := component.Lookup("xf.lua")
	require.True(t, ok)

	schema := compileSchema(t, lua)

	require.Error(t, schema.Validate(map[string]any{}))
	require.Error(
		t,
		schema.Validate(
			map[string]any{"script": "return {}", "script_name": "common"},
		),
	)
	require.NoError(t, schema.Validate(map[string]any{"script": "return {}"}))
	require.NoError(t, schema.Validate(map[string]any{"script_name": "common"}))
}

func TestHTTPProperties(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("src.http")
	require.True(t, ok)
	require.Equal(t, "card_uuid", def.Connection.InlineProperty)
	require.Empty(
		t,
		def.Validate(
			[]byte(
				`{"card_uuid":"https://example.test/data","options":{"timeout":"2s"}}`,
			),
			nil,
		),
	)

	issues := def.Validate(
		[]byte(`{"card_uuid":"wrong","options":{"timeout":"never"}}`),
		nil,
	)
	require.Len(t, issues, 2)
	require.Equal(t, "/card_uuid", issues[0].Path)
	require.Equal(t, "/options/timeout", issues[1].Path)

	const withUserInfo = "https://user:token@example.test/data"

	issues = def.Validate([]byte(`{"card_uuid":"`+withUserInfo+`"}`), nil)
	require.Len(t, issues, 1)
	require.Equal(t, "/card_uuid", issues[0].Path)
	require.NotContains(t, issues[0].Message, withUserInfo)
	require.Error(
		t,
		compileSchema(
			t,
			def,
		).Validate(map[string]any{"card_uuid": withUserInfo}),
	)
}

func compileSchema(t *testing.T, def component.Def) *jsonschema.Schema {
	t.Helper()

	raw, err := json.Marshal(def.Schema())
	require.NoError(t, err)

	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	require.NoError(t, err)

	compiler := jsonschema.NewCompiler()

	const schemaURL = "https://example.test/component.json"

	require.NoError(t, compiler.AddResource(schemaURL, doc))

	schema, err := compiler.Compile(schemaURL)
	require.NoError(t, err, def.Name)

	return schema
}

func TestZabbixQueryValidation(t *testing.T) {
	def, ok := component.Lookup("src.zabbix")
	require.True(t, ok)
	require.Empty(
		t,
		def.Validate(
			[]byte(`{"query":"{\"method\":\"host.get\",\"params\":{}}"}`),
			nil,
		),
	)

	for _, properties := range []string{
		`{"query":"[]"}`,
		`{"query":"{\"method\":\"host.get\",\"extra\":{}}"}`,
		`{"query":"{\"method\":\"host.delete.get\"}"}`,
	} {
		got := def.Validate([]byte(properties), nil)
		require.Len(t, got, 1)
		require.Equal(t, "/query", got[0].Path)
	}
}

func TestGrafanaRejectsUnknownMode(t *testing.T) {
	def, ok := component.Lookup("src.grafana_alerts")
	require.True(t, ok)

	err := compileSchema(t, def).Validate(map[string]any{"query": "silences"})
	require.ErrorContains(t, err, "active")
	require.ErrorContains(t, err, "rules")
	require.ErrorContains(t, err, "history")
}

func TestFieldLists(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"xf.project", "xf.dropcol", "xf.reorder"} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		require.NoError(
			t,
			schema.Validate(
				map[string]any{
					"table":  "orders",
					"fields": []any{"paid", "id"},
				},
			),
		)

		for _, fields := range [][]any{{}, {""}, {"id", "id"}, {1}} {
			require.Error(
				t,
				schema.Validate(
					map[string]any{"table": "orders", "fields": fields},
				),
			)
		}
	}
}

func TestRename(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.rename")
	require.True(t, ok)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"table":   "orders",
		"mapping": []any{map[string]any{"from": "id", "to": "order_id"}},
	}
	require.NoError(t, schema.Validate(props))

	props["mappingFile"] = "rename.csv"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.02.1.
func TestCast(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.cast")
	require.True(t, ok)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	rule := map[string]any{
		"column":      "amount",
		"target_type": "decimal",
		"rounding":    "half_away",
	}
	props := map[string]any{"table": "orders", "casts": []any{rule}}
	require.NoError(t, schema.Validate(props))

	for key, bad := range map[string]any{
		"target_type": "variant", "column": "", "rounding": "auto",
		"on_error": "reject", "format": "", "sql": "select 1",
	} {
		invalid := maps.Clone(rule)

		invalid[key] = bad
		props["casts"] = []any{invalid}
		require.Error(t, schema.Validate(props), key)
	}

	props["casts"] = []any{}
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.02.2.
func TestFieldExpressions(t *testing.T) {
	t.Parallel()

	field := map[string]any{"column": "price"}
	value := map[string]any{"type": "decimal", "value": "1.23445"}
	expr := map[string]any{"op": "mul", "left": field, "right": value}

	for _, tc := range []struct {
		name, title, key string
		valid, invalid   any
	}{
		{"xf.addcol", "Добавление поля", "expression", expr, "select 1"},
		{"xf.coalesce", "Заполнение NULL", "values", []any{field, value}, []any{expr}},
	} {
		def, ok := component.Lookup(tc.name)
		require.True(t, ok, tc.name)
		require.Equal(t, tc.title, def.Title)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{
			"table":       "orders",
			"column":      "total",
			"target_type": "decimal",
			tc.key:        tc.valid,
		}
		require.NoError(t, schema.Validate(props))

		for key, bad := range map[string]any{
			tc.key: tc.invalid, "target_type": "variant", "column": "", "table": "",
			"on_error": "skip", "rounding": "auto", "sql": "select 1",
		} {
			invalid := maps.Clone(props)

			invalid[key] = bad
			require.Error(t, schema.Validate(invalid), key)
		}
	}
}

// № 037 @D11.08.1.
func TestUUID(t *testing.T) {
	t.Parallel()

	checkGeneratedColumn(t, "xf.uuid", "Добавить UUID", "row_id")
}

// № 037 @D11.16.9.
func TestDateTimeNow(t *testing.T) {
	t.Parallel()

	checkGeneratedColumn(t, "xf.dt.now", "Момент расчёта", "loaded_at")
}

func checkGeneratedColumn(t *testing.T, name, title, column string) {
	t.Helper()

	def, ok := component.Lookup(name)
	require.True(t, ok)
	require.Equal(t, title, def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	require.Equal(t, column, *schema.Properties["column"].Default)

	props := map[string]any{"table": "orders", "column": "event_id"}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		invalid := maps.Clone(props)
		delete(invalid, key)
		require.Error(t, schema.Validate(invalid), key)

		invalid[key] = ""
		require.Error(t, schema.Validate(invalid), key)
	}

	props["target_type"] = "string"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.08.2.
func TestSurrogateKey(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.surrogatekey")
	require.True(t, ok)
	require.Equal(t, "Суррогатный ключ", def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	require.Equal(t, "surrogate_key", *schema.Properties["column"].Default)
	require.Equal(t, "hash", *schema.Properties["mode"].Default)

	props := map[string]any{
		"table":  "orders",
		"column": "sk",
		"fields": []any{"id"},
	}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		invalid := maps.Clone(props)
		delete(invalid, key)
		require.Error(t, schema.Validate(invalid), key)
	}

	for _, mode := range []string{"hash", "sequence"} {
		props["mode"] = mode
		require.NoError(t, schema.Validate(props))
	}

	props["separator"] = "||"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.02.3.
func TestCompare(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.compare")
	require.True(t, ok)
	require.Equal(t, "Сравнение полей", def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"table": "orders", "left": "amount", "right": "limit", "column": "over",
	}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		invalid := maps.Clone(props)
		delete(invalid, key)
		require.Error(t, schema.Validate(invalid), key)

		invalid[key] = ""
		require.Error(t, schema.Validate(invalid), key)
	}

	for _, op := range []string{"eq", "neq", "lt", "le", "gt", "ge"} {
		props["op"] = op
		require.NoError(t, schema.Validate(props), op)
	}

	props["target_type"] = "bool"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.03.1.
func TestFilter(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.filter")
	require.True(t, ok)
	require.Equal(t, "Фильтр строк", def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	condition := map[string]any{"column": "status", "op": "is_null"}
	props := map[string]any{"table": "orders", "conditions": []any{condition}}
	require.NoError(t, schema.Validate(props))

	require.Error(
		t,
		schema.Validate(
			map[string]any{"table": "orders", "conditions": []any{}},
		),
	)
	require.Error(
		t,
		schema.Validate(
			map[string]any{
				"table":      "orders",
				"conditions": []any{condition},
				"sql":        "select 1",
			},
		),
	)

	for _, tc := range []struct {
		ops      []string
		min, max int
	}{
		{[]string{"is_null", "is_not_null"}, 0, 0},
		{[]string{"eq", "neq", "gt", "ge", "lt", "le", "like", "not_like", "starts_with", "ends_with", "contains"}, 1, 1},
		{[]string{"between"}, 2, 2},
		{[]string{"in", "not_in"}, 1, 3},
	} {
		for _, op := range tc.ops {
			condition["op"] = op
			delete(condition, "values")

			for count := -1; count <= 3; count++ {
				if count >= 0 {
					condition["values"] = []any{"", "a,b", "c"}[:count]
				}

				err := schema.Validate(props)
				if count > tc.max || (tc.min > 0 && count < tc.min) {
					require.Error(t, err, op, count)
				} else {
					require.NoError(t, err, op, count)
				}
			}
		}
	}
}

// № 037 @D11.03.2.
func TestDistinct(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.distinct")
	require.True(t, ok)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, "Уникальные строки", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)

	for _, tc := range []struct {
		props string
		valid bool
	}{
		{`{"table":"orders"}`, true},
		{`{"table":"orders","columns":[],"order_by":[]}`, true},
		{`{"table":"orders","columns":["id"],"order_by":["id","name"]}`, true},
		{`{}`, false},
		{`{"table":""}`, false},
		{`{"table":"orders","columns":"id"}`, false},
		{`{"table":"orders","order_by":["id"]}`, false},
		{`{"table":"orders","columns":[],"order_by":["id"]}`, false},
		{`{"table":"orders","columns":["id","id"]}`, false},
		{`{"table":"orders","columns":["id"],"order_by":[""]}`, false},
		{`{"table":"orders","sql":"select 1"}`, false},
	} {
		var props map[string]any

		require.NoError(t, json.Unmarshal([]byte(tc.props), &props))
		require.Equal(t, tc.valid, schema.Validate(props) == nil, tc.props)
	}
}

// № 037 @D11.03.3.
func TestRowOrder(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{
		"xf.sort": "Сортировка",
		"xf.topn": "Первые N строк",
		"xf.skip": "Пропустить N строк",
	} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, title, def.Title)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{"table": "orders"}
		require.Error(t, schema.Validate(props))

		if name != "xf.sort" {
			props["count"] = 0
			require.NoError(t, schema.Validate(props))
		}

		props["order_by"] = []any{}
		require.Equal(t, name == "xf.sort", schema.Validate(props) != nil)

		props["order_by"] = []any{
			map[string]any{"column": "client"},
			map[string]any{
				"column":    "amount",
				"direction": "desc",
				"nulls":     "first",
			},
		}
		require.NoError(t, schema.Validate(props))

		props["count"] = 2147483647
		require.Equal(t, name == "xf.sort", schema.Validate(props) != nil)
	}
}

// № 037 @D11.09.1.
func TestSample(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.sample")
	require.True(t, ok)
	require.Equal(t, "Случайная выборка", def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	require.Equal(t, json.Number("100"), *schema.Properties["count"].Default)
	require.Equal(t, json.Number("0"), *schema.Properties["seed"].Default)

	props := map[string]any{"table": "orders", "count": 0}
	require.NoError(t, schema.Validate(props))

	for _, key := range []string{"count", "seed"} {
		for _, invalid := range []any{-1, 0.5, 2147483648, "2", nil} {
			props[key] = invalid
			require.Error(t, schema.Validate(props), key)
		}

		props[key] = 2147483647
		require.NoError(t, schema.Validate(props))
	}
}

// № 037 @D11.04 @D11.10.1.
func TestGroupCount(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{
		"xf.count":   "Количество строк",
		"xf.groupby": "Группировка",
		"xf.rollup":  "Подытоги по иерархии",
		"xf.cube":    "Подытоги по сочетаниям",
	} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, title, def.Title)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{"table": "orders"}
		require.Equal(t, name == "xf.count", schema.Validate(props) == nil)

		metric := map[string]any{"func": "count", "output": "total"}

		props["aggregations"] = []any{metric}
		require.Equal(t, name == "xf.groupby", schema.Validate(props) == nil)

		if name == "xf.count" {
			continue
		}

		props["group_by"] = []any{}
		require.Equal(t, name == "xf.groupby", schema.Validate(props) == nil)

		props["group_by"] = []any{"a", "b", "c", "d", "e", "f"}
		require.NoError(t, schema.Validate(props))

		props["group_by"] = []any{"a", "b", "c", "d", "e", "f", "g"}
		require.Equal(t, name == "xf.groupby", schema.Validate(props) == nil)

		props["group_by"] = []any{"region"}

		for _, fn := range []string{"count", "count_distinct", "approx_count_distinct", "sum", "avg", "min", "max", "first", "last", "array_agg"} {
			metric["func"] = fn
			delete(metric, "column")
			require.Equal(t, fn == "count", schema.Validate(props) == nil, fn)

			metric["column"] = "amount"

			require.NoError(t, schema.Validate(props), fn)
		}
	}
}

// № 037 @D11.10.2.
func TestWindowAggregates(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{
		"xf.aggwin":     "Итог по группе",
		"xf.cumulative": "Нарастающий итог",
	} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, title, def.Title)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		require.Equal(t, "sum", *schema.Properties["func"].Default)

		props := map[string]any{
			"table":         "orders",
			"column":        "amount",
			"func":          "sum",
			"output_column": "total",
		}
		require.Equal(t, name == "xf.aggwin", schema.Validate(props) == nil)

		props["order_by"] = []any{}
		require.Equal(t, name == "xf.aggwin", schema.Validate(props) == nil)

		props["order_by"] = []any{map[string]any{"column": "day"}}
		props["group_by"] = []any{"region"}

		for _, fn := range []string{"sum", "avg", "count", "min", "max"} {
			props["func"] = fn
			require.NoError(t, schema.Validate(props), fn)
		}

		props["func"] = "first"
		require.Error(t, schema.Validate(props))
	}
}

// № 037 @D11.12.1.
func TestWindowOperations(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, title string
		column      bool
		number      string
		min         int
		initial     json.Number
	}{
		{"xf.rownum", "Номер строки", false, "", 0, ""},
		{"xf.rank", "Ранг", false, "", 0, ""},
		{"xf.denserank", "Плотный ранг", false, "", 0, ""},
		{"xf.ntile", "Номер части", false, "buckets", 1, "4"},
		{"xf.lead", "Следующее значение", true, "offset", 0, "1"},
		{"xf.lag", "Предыдущее значение", true, "offset", 0, "1"},
		{"xf.first", "Первое значение", true, "", 0, ""},
		{"xf.last", "Последнее значение", true, "", 0, ""},
	} {
		def, ok := component.Lookup(tc.name)
		require.True(t, ok, tc.name)
		require.Equal(t, tc.title, def.Title)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{
			"table":         "orders",
			"output_column": "result",
			"order_by":      []any{map[string]any{"column": "day"}},
		}

		if tc.column {
			props["column"] = "amount"
		}

		if tc.number != "" {
			require.Equal(t, tc.initial, *schema.Properties[tc.number].Default)

			for _, bad := range []any{tc.min - 1, 0.5, 100001} {
				props[tc.number] = bad
				require.Error(t, schema.Validate(props))
			}

			props[tc.number] = 100000
			require.NoError(t, schema.Validate(props))

			props[tc.number] = tc.min
		}

		require.NoError(t, schema.Validate(props), tc.name)
		require.Len(t, schema.Properties, len(props)+1)

		for key, value := range props {
			delete(props, key)
			require.Error(t, schema.Validate(props), key)

			props[key] = value
		}
	}
}

// № 037 @D11.10.3.
func TestApproxQuantile(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.approx.quantile")
	require.True(t, ok)
	require.Equal(t, "Приближённый квантиль", def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	require.Equal(t, json.Number("0.5"), *schema.Properties["quantile"].Default)

	props := map[string]any{
		"table":         "orders",
		"column":        "amount",
		"quantile":      0.95,
		"output_column": "p95",
	}
	require.NoError(t, schema.Validate(props))

	props["group_by"] = []any{}
	require.NoError(t, schema.Validate(props))

	props["group_by"] = []any{""}
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.05 @D11.11.
func TestJoinComponents(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{
		"xf.join":       "Соединить таблицы",
		"xf.join.cross": "Все пары строк",
		"xf.lookup":     "Дополнить из справочника",
		"xf.semi":       "Оставить совпадения",
		"xf.anti":       "Исключить совпадения",
	} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, title, def.Title)
		require.Equal(t, component.InputRule{Min: 2, Max: 2}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{
			"left_table": "orders", "right_table": "regions",
		}
		require.Equal(t, name == "xf.join.cross", schema.Validate(props) == nil)

		props["keys"] = []any{map[string]any{"left": "customer", "right": "id"}}
		require.Equal(
			t,
			name != "xf.join" && name != "xf.join.cross",
			schema.Validate(props) == nil,
		)

		for _, kind := range []string{"inner", "left", "right", "full"} {
			props["join_type"] = kind
			require.Equal(t, name == "xf.join", schema.Validate(props) == nil)
		}
	}
}

// № 037 @D11.06.
func TestSetOperations(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{
		"xf.union":     "Объединить без повторов",
		"xf.unionall":  "Объединить с повторами",
		"xf.intersect": "Оставить общие строки",
		"xf.except":    "Вычесть строки",
	} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, title, def.Title)
		require.Equal(t, component.InputRule{Min: 2, Max: 3}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{"tables": []any{"b", "a"}}
		require.NoError(t, schema.Validate(props))

		props["tables"] = []any{"c", "a", "b"}
		for _, mode := range []string{"name", "position"} {
			props["match_by"] = mode
			require.NoError(t, schema.Validate(props))
		}
	}
}

// № 037 @D11.07.
func TestMapComponent(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.map")
	require.True(t, ok)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, "Сопоставить поля", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 4}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"main_table": "orders",
		"fields": []any{
			map[string]any{
				"table": "orders",
				"field": "id",
				"name":  "order_id",
			},
		},
	}
	require.NoError(t, schema.Validate(props))

	lookups := make([]any, 0, 4)
	for _, table := range []string{"cities", "tags", "codes", "users"} {
		props["lookups"] = lookups
		require.NoError(t, schema.Validate(props))

		lookups = append(lookups, map[string]any{
			"table": table,
			"keys":  []any{map[string]any{"left": "customer", "right": "id"}},
		})
	}

	props["lookups"] = lookups
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.09.2.
func TestRankFilter(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.rank.filter")
	require.True(t, ok)
	require.Equal(t, "Первые N строк в группе", def.Title)
	require.Equal(t, component.Transform, def.Kind)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	require.Equal(t, json.Number("10"), *schema.Properties["count"].Default)

	props := map[string]any{
		"table":    "orders",
		"order_by": []any{map[string]any{"column": "amount"}},
		"count":    1,
	}
	require.NoError(t, schema.Validate(props))

	props["group_by"] = []any{"region", "city"}
	props["count"] = 2147483647
	require.NoError(t, schema.Validate(props))

	for _, invalid := range []any{-1, 0, 1.5, 2147483648, "2", nil} {
		props["count"] = invalid
		require.Error(t, schema.Validate(props))
	}
}

// № 037 @D11.09.3.
func TestFill(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"xf.fill_forward", "xf.fill_backward", "xf.fill_constant"} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, component.Transform, def.Kind)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{"table": "series", "column": "v"}
		require.Error(t, schema.Validate(props))

		if name == "xf.fill_constant" {
			props["value"] = ""
			require.NoError(t, schema.Validate(props))

			props["group_by"] = []any{"sensor"}
		} else {
			props["order_by"] = []any{map[string]any{"column": "t"}}
			require.NoError(t, schema.Validate(props))

			props["value"] = "0"
		}

		require.Error(t, schema.Validate(props))
	}
}

// № 037 @D11.12.2.
func TestSessionize(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.sessionize")
	require.True(t, ok)
	require.Equal(t, "Сессии событий", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	for key, value := range map[string]any{
		"gap": json.Number("30"), "gap_unit": "minutes", "emit_seq": true,
		"session_column": "session_id", "seq_column": "session_seq",
	} {
		require.Equal(t, value, *schema.Properties[key].Default)
	}

	props := map[string]any{"table": "events", "time_column": "ts"}
	require.Error(t, schema.Validate(props))

	props["gap"] = 0.5
	require.NoError(t, schema.Validate(props))

	props["order_by"] = []any{}
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.15.9.
func TestTextToColumns(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.tocolumns")
	require.True(t, ok)
	require.Equal(t, "Разбить на поля", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"table":          "orders",
		"column":         "tags",
		"delimiter":      " ",
		"output_columns": "a, b",
	}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		missing := maps.Clone(props)
		delete(missing, key)
		require.Error(t, schema.Validate(missing), key)
	}

	props["drop_source"] = true
	require.NoError(t, schema.Validate(props))

	props["output_column"] = "parts"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.13.1.
func TestSplit(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.split")
	require.True(t, ok)
	require.Equal(t, "Разбить в список", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{"table": "orders"}
	require.Error(t, schema.Validate(props))

	props["column"] = "tags"
	require.NoError(t, schema.Validate(props))

	props["separator"] = ""
	require.NoError(t, schema.Validate(props))

	props["separator"] = 1
	require.Error(t, schema.Validate(props))

	props["separator"] = " "
	props["output_column"] = "parts"
	require.NoError(t, schema.Validate(props))

	props["extra"] = true
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.13.2.
func TestStringTransforms(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		options map[string]any
	}{
		{"xf.hash", map[string]any{"algorithm": "sha256"}},
		{"xf.format", map[string]any{"pattern": "Заказ № %04d"}},
		{"xf.concat", map[string]any{"suffix": "  "}},
		{"xf.num.abs", nil},
		{"xf.num.sqrt", nil},
		{"xf.num.bucketize", map[string]any{"low": -1, "high": 5.5, "buckets": 10}},
		{"xf.num.bucketize", map[string]any{"bounds": "18,65", "labels": "a,b,c"}},
		{"xf.num.log", map[string]any{"base": 0.5}},
		{"xf.num.power", map[string]any{"exponent": -0.5}},
		{"xf.text.reverse", nil},
		{"xf.text.slug", nil},
		{"xf.text.strip_html", nil},
		{"xf.trim", nil},
		{"xf.case", map[string]any{"mode": "title"}},
		{"xf.length", map[string]any{"unit": "bytes"}},
		{"xf.substring", map[string]any{"start": 2147483647, "length": -2147483647}},
	} {
		def, ok := component.Lookup(tc.name)
		require.True(t, ok, tc.name)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)
		require.Zero(t, def.Connection)

		schema := compileSchema(t, def)
		props := map[string]any{"table": "orders", "column": "tags"}
		require.NoError(t, schema.Validate(props))
		maps.Copy(props, tc.options)

		props["output_column"] = "result"
		require.NoError(t, schema.Validate(props))

		props["extra"] = true
		require.Error(t, schema.Validate(props))
	}
}

// № 037 @D11.16.1 @D11.16.2.
func TestDateTimeFormats(t *testing.T) {
	t.Parallel()

	for name, title := range map[string]string{
		"xf.dt.parse":  "Разбор даты и времени",
		"xf.dt.format": "Форматирование даты и времени",
	} {
		def, ok := component.Lookup(name)
		require.True(t, ok, name)
		require.Equal(t, title, def.Title)
		require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
		require.Equal(t, 1, def.Outputs)

		properties, ok := def.Schema()["properties"].(map[string]any)
		require.True(t, ok)

		format, ok := properties["format"].(map[string]any)
		require.True(t, ok)
		require.Equal(t, "%Y-%m-%d", format["default"])
		require.Equal(t, []string{
			"%Y-%m-%d", "%d.%m.%Y", "%d/%m/%Y",
			"%Y-%m-%d %H:%M:%S", "%Y-%m-%dT%H:%M:%S%z", "%Y-%m-%d %H:%M:%S%z",
		}, format["enum"])
	}
}

// № 037 @D11.15.3.
func TestTextBase64(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.base64")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	properties, ok := def.Schema()["properties"].(map[string]any)
	require.True(t, ok)

	mode, ok := properties["mode"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "encode", mode["default"])

	schema := compileSchema(t, def)
	props := map[string]any{"table": "messages", "column": "body"}
	require.NoError(t, schema.Validate(props))

	props["output_column"] = "result"
	for _, value := range []string{"encode", "decode"} {
		props["mode"] = value
		require.NoError(t, schema.Validate(props))
	}
}

// № 037 @D11.15.1.
func TestURLParse(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.url.parse")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	properties, ok := def.Schema()["properties"].(map[string]any)
	require.True(t, ok)

	kind, ok := properties["kind"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "host", kind["default"])

	schema := compileSchema(t, def)
	props := map[string]any{"table": "visits", "column": "url"}
	require.NoError(t, schema.Validate(props))

	props["output_column"] = "part"
	for _, part := range []string{"scheme", "host", "port", "path", "query", "fragment"} {
		props["kind"] = part
		require.NoError(t, schema.Validate(props))
	}
}

// № 037 @D11.14.1.
func TestTextMatch(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.match")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{"table": "orders", "column": "tags"}
	require.Error(t, schema.Validate(props))

	props["needle"] = " "
	require.NoError(t, schema.Validate(props))

	props["output_column"] = "found"
	for _, mode := range []string{"contains", "starts_with", "ends_with"} {
		props["mode"] = mode
		require.NoError(t, schema.Validate(props))
	}

	props["extra"] = true
	require.Error(t, schema.Validate(props))
}

func TestTextReplace(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.replace")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{"table": "orders", "column": "tags", "search": " "}
	require.NoError(t, schema.Validate(props))

	props["replacement"] = ""
	props["output_column"] = "clean"
	require.NoError(t, schema.Validate(props))

	for _, key := range []string{"search", "replacement"} {
		valid := props[key]

		props[key] = "x\x00"
		require.Error(t, schema.Validate(props))

		props[key] = valid
	}

	props["mode"] = "regex"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.14.3.
func TestRegexMatch(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.regex.match")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"table":   "orders",
		"column":  "tags",
		"pattern": "A[0-9]+",
	}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		missing := maps.Clone(props)
		delete(missing, key)
		require.Error(t, schema.Validate(missing))
	}

	props["output_column"] = "found"
	require.NoError(t, schema.Validate(props))

	props["mode"] = "contains"
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.14.5.
func TestRegexReplace(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.regex")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"table":   "orders",
		"column":  "tag",
		"pattern": "(A)",
	}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		missing := maps.Clone(props)
		delete(missing, key)
		require.Error(t, schema.Validate(missing))
	}

	props["output_column"] = "code"
	props["replacement"] = ""
	require.NoError(t, schema.Validate(props))

	props["replacement"] = 1
	require.Error(t, schema.Validate(props))

	props["replacement"] = `\1`
	props["group_index"] = 1
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.14.4.
func TestRegexExtract(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.regex.extract")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	schema := compileSchema(t, def)
	props := map[string]any{
		"table":   "orders",
		"column":  "tag",
		"pattern": "(A)",
	}
	require.NoError(t, schema.Validate(props))

	for key := range props {
		missing := maps.Clone(props)
		delete(missing, key)
		require.Error(t, schema.Validate(missing))
	}

	props["group_names"] = "kind"
	props["output_column"] = "part"
	props["group_index"] = 9
	require.NoError(t, schema.Validate(props))

	for _, index := range []any{-1, 10, 1.5, "1", nil} {
		props["group_index"] = index
		require.Error(t, schema.Validate(props))
	}

	delete(props, "group_index")

	props["unknown"] = 1
	require.Error(t, schema.Validate(props))
}

// № 037 @D11.15.2.
func TestTextSimilarity(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.similarity")
	require.True(t, ok)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	properties, ok := def.Schema()["properties"].(map[string]any)
	require.True(t, ok)

	algorithm, ok := properties["algorithm"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "levenshtein", algorithm["default"])

	schema := compileSchema(t, def)
	props := map[string]any{
		"table":        "orders",
		"left_column":  "a",
		"right_column": "b",
	}
	require.NoError(t, schema.Validate(props))

	props["output_column"] = "score"
	for _, metric := range []string{"levenshtein", "damerau_levenshtein", "jaccard", "jaro_winkler"} {
		props["algorithm"] = metric
		require.NoError(t, schema.Validate(props))
	}
}

// № 037 @D11.15.6.
func TestTextRepeat(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.repeat")
	require.True(t, ok)
	require.Equal(t, "Повтор строки", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	properties, ok := def.Schema()["properties"].(map[string]any)
	require.True(t, ok)

	count, ok := properties["count"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, 2, count["default"])
}

// № 037 @D11.15.4.
func TestTextPadding(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.text.padding")
	require.True(t, ok)
	require.Equal(t, "Дополнение строки", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)
	require.Zero(t, def.Connection)

	properties, ok := def.Schema()["properties"].(map[string]any)
	require.True(t, ok)

	for key, initial := range map[string]any{"length": 10, "side": "left"} {
		field, found := properties[key].(map[string]any)
		require.True(t, found)
		require.Equal(t, initial, field["default"])
	}

	schema := compileSchema(t, def)
	props := map[string]any{"table": "orders", "column": "code", "length": 1}
	require.NoError(t, schema.Validate(props))

	props["side"], props["fill"], props["output_column"] = "left", "", "padded"
	require.NoError(t, schema.Validate(props))
}

// № 037 @D11.16.3.
func TestDateTimeExtract(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.extract")
	require.True(t, ok)
	require.Equal(t, "Извлечение части даты", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	properties, ok := def.Schema()["properties"].(map[string]any)
	require.True(t, ok)

	unit, ok := properties["unit"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "day", unit["default"])
	require.Equal(t, []string{
		"day", "year", "quarter", "month", "week", "hour", "minute", "second",
		"dayofweek", "isodow", "dayofyear", "epoch",
	}, unit["enum"])
}

// @D11.16.4 № 037.
func TestDateDiff(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.diff")
	require.True(t, ok)
	require.Equal(t, "Разность дат", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(
		t,
		[]string{"table", "start_column", "end_column"},
		schema["required"],
	)

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Equal(
		t,
		map[string]any{
			"type":    "string",
			"enum":    component.DateTimeUnits(),
			"default": "day",
		},
		props["unit"],
	)
	require.Subset(
		t,
		props["output_column"],
		map[string]any{"default": "date_diff"},
	)
}

// № 037 @D11.16.5.
func TestDateAdd(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.add")
	require.True(t, ok)
	require.Equal(t, "Сдвиг даты", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(t, []string{"table", "column"}, schema["required"])

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, map[string]any{
		"type": "string",
		"enum": []string{
			"day",
			"year",
			"quarter",
			"month",
			"week",
			"hour",
			"minute",
			"second",
		},
		"default": "day",
	}, props["unit"])
	require.Subset(t, props["amount"], map[string]any{"default": 1})
}

// № 037 @D11.16.6.
func TestDateTimeTrunc(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.trunc")
	require.True(t, ok)
	require.Equal(t, "Начало периода", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(t, []string{"table", "column"}, schema["required"])

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, props, "output_column")
	require.Equal(t, map[string]any{
		"type":    "string",
		"enum":    component.DateTimeUnits(),
		"default": "day",
	}, props["unit"])
}

// № 037 @D11.16.7.
func TestDateTimeZone(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.tz")
	require.True(t, ok)
	require.Equal(t, "Часовой пояс", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(
		t,
		[]string{"table", "column", "timezone"},
		schema["required"],
	)

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, props, "output_column")
	require.Equal(
		t,
		map[string]any{"type": "string", "minLength": 1},
		props["timezone"],
	)
}

func TestValidTimeZone(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"UTC", "America/New_York", "Etc/GMT+1"} {
		require.True(t, component.ValidTimeZone(name), name)
	}

	for _, name := range []string{
		"", "Local", "localtime", "posixrules", "posix/UTC", "right/UTC",
		"Europe//Moscow", "Europe/../UTC", "/UTC", "Unknown/Zone",
	} {
		require.False(t, component.ValidTimeZone(name), name)
	}
}

// № 037 @D11.16.8.
func TestDateBin(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.bin")
	require.True(t, ok)
	require.Equal(t, "Начало интервала", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(t, []string{"table", "column"}, schema["required"])

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, props, "output_column")
	require.Equal(t, map[string]any{
		"type": "integer", "minimum": 1, "maximum": 100_000_000, "default": 5,
	}, props["count"])
	require.Equal(t, map[string]any{
		"type":    "string",
		"enum":    []string{"minute", "second", "hour", "day"},
		"default": "minute",
	}, props["unit"])
}

// № 037 @D11.16.10.
func TestDateEpoch(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.dt.epoch")
	require.True(t, ok)
	require.Equal(t, "Время Unix", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(t, []string{"table", "column"}, schema["required"])

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, props, "output_column")
	require.Equal(t, map[string]any{
		"type": "string", "enum": []string{"to", "from"}, "default": "to",
	}, props["mode"])
}

// № 037 @D11.17.1.
func TestNumericRound(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.num.round")
	require.True(t, ok)
	require.Equal(t, "Округление", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(t, []string{"table", "column"}, schema["required"])

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, props, "output_column")
	require.Equal(t, map[string]any{
		"type": "integer", "minimum": -18, "maximum": 18, "default": 0,
	}, props["decimals"])
}

// № 037 @D11.17.2.
func TestNumericMod(t *testing.T) {
	t.Parallel()

	def, ok := component.Lookup("xf.num.mod")
	require.True(t, ok)
	require.Equal(t, "Остаток от деления", def.Title)
	require.Equal(t, component.InputRule{Min: 1, Max: 1}, def.Inputs)
	require.Equal(t, 1, def.Outputs)

	schema := def.Schema()
	require.ElementsMatch(
		t,
		[]string{"table", "column", "divisor"},
		schema["required"],
	)

	props, ok := schema["properties"].(map[string]any)
	require.True(t, ok)
	require.Contains(t, props, "output_column")
	require.Equal(t, map[string]any{
		"type": "string", "enum": []string{"stop", "round"}, "default": "stop",
	}, props["on_precision_loss"])

	compiled := compileSchema(t, def)
	for _, divisor := range []string{
		"0", "-0.00", "1." + strings.Repeat("9", 38), "+2.5", strings.Repeat("9", 38),
	} {
		err := compiled.Validate(
			map[string]any{
				"table":   "sales",
				"column":  "amount",
				"divisor": divisor,
			},
		)
		require.Equal(t, component.ValidDivisor(divisor), err == nil, divisor)
	}
}
