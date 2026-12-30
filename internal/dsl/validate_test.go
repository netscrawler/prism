package dsl_test

import (
	"fmt"
	"strings"
	"testing"

	"prism/internal/connection"
	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

const (
	reportStart = `{"schema_version":2,"name":"orders","title":"Orders","evaluation":"true","nodes":[`
	sourceNode  = `{
	"id": "orders",
	"component": "src.postgres",
	"connection": "orders_db",
	"properties": {"query":"select 1"}
}`
)

func sinkNode(input, table string) string {
	return fmt.Sprintf(`{
		"id": "report", "component": "snk.report", "inputs": [%q],
		"properties": {"title": "Orders", "formats": ["html"], "layout": {
			"page": {"orientation":"portrait"},
			"rows":[{"blocks":[{"id":"orders","type":"table","w":12,"table":%q}]}]
		}}
	}`, input, table)
}

func reportDocument(nodes ...string) []byte {
	return []byte(
		reportStart +
			strings.Join(
				nodes,
				",",
			) + `]}`,
	)
}

func fieldKeys(fields []dsl.FieldError) []string {
	keys := make([]string, 0, len(fields))
	for _, field := range fields {
		keys = append(keys, field.Path+" "+field.Code)
	}

	return keys
}

func TestValidateGraph(t *testing.T) {
	t.Parallel()

	const (
		sqlA = `{"id":"a","component":"xf.sql","inputs":["b"],"properties":{"sql":"select 1"}}`
		sqlB = `{"id":"b","component":"xf.sql","inputs":["a"],"properties":{"sql":"select 1"}}`
	)

	withInput := strings.Replace(
		sourceNode,
		`"properties":`,
		`"inputs":["a"],"properties":`,
		1,
	)
	withReservedOutput := strings.Replace(
		sourceNode,
		`"properties":`,
		`"output":"_params","properties":`,
		1,
	)
	sameOutput := strings.Replace(
		sourceNode,
		`"id": "orders"`,
		`"id":"second","output":"orders"`,
		1,
	)
	conflict := `{"id":"a","component":"xf.sql","inputs":["orders","second"],"properties":{"sql":"select 1"}}`
	sinkAsInput := `{"id":"a","component":"xf.sql","inputs":["report"],"properties":{"sql":"select 1"}}`
	extraProperty := `{"id":"a","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select 1","query":"x"}}`

	for _, tc := range []struct {
		name  string
		nodes []string
		want  []string
	}{
		{
			"cycle",
			[]string{sinkNode("a", "a"), sqlA, sqlB},
			[]string{"/nodes/1/inputs cycle"},
		},
		{
			"source input",
			[]string{withInput, sinkNode("orders", "orders")},
			[]string{"/nodes/0/inputs input_count"},
		},
		{
			"missing source",
			[]string{sinkNode("unknown", "unknown")},
			[]string{"/nodes/0/inputs/0 unknown_input"},
		},
		{
			"sink as input",
			[]string{sourceNode, sinkNode("orders", "orders"), sinkAsInput},
			[]string{"/nodes/2/inputs/0 sink_as_input"},
		},
		{
			"unknown component",
			[]string{strings.Replace(sourceNode, "src.postgres", "src.oracle", 1), sinkNode("orders", "orders")},
			[]string{"/nodes/0/component unknown_component"},
		},
		{
			"unknown property",
			[]string{sourceNode, extraProperty, sinkNode("a", "a")},
			[]string{"/nodes/1/properties/query unknown_field"},
		},
		{
			"topn output name conflict",
			[]string{sourceNode, `{"id":"second","component":"xf.topn","inputs":["orders"],"output":"orders","properties":{"table":"orders","count":1}}`, conflict, sinkNode("a", "a")},
			[]string{"/nodes/0/output table_name_conflict", "/nodes/1/output table_name_conflict"},
		},
		{
			"distinct output name conflict",
			[]string{sourceNode, `{"id":"second","component":"xf.distinct","inputs":["orders"],"output":"orders","properties":{"table":"orders"}}`, conflict, sinkNode("a", "a")},
			[]string{"/nodes/0/output table_name_conflict", "/nodes/1/output table_name_conflict"},
		},
		{
			"filter output name conflict",
			[]string{sourceNode, `{"id":"second","component":"xf.filter","inputs":["orders"],"output":"orders","properties":{"table":"orders","conditions":[{"column":"id","op":"is_null"}]}}`, conflict, sinkNode("a", "a")},
			[]string{"/nodes/0/output table_name_conflict", "/nodes/1/output table_name_conflict"},
		},
		{
			"output name conflict",
			[]string{sourceNode, sameOutput, conflict, sinkNode("a", "a")},
			[]string{"/nodes/0/output table_name_conflict", "/nodes/1/output table_name_conflict"},
		},
		{
			"reserved output",
			[]string{withReservedOutput, sinkNode("orders", "_params")},
			[]string{"/nodes/0/output reserved_table_name"},
		},
		{
			"reserved output ignoring ASCII case",
			[]string{strings.Replace(withReservedOutput, "_params", "_PaRaMs", 1), sinkNode("orders", "_PaRaMs")},
			[]string{"/nodes/0/output reserved_table_name"},
		},
		{
			"missing report",
			[]string{sourceNode},
			[]string{"/nodes missing_report_output"},
		},
		{
			"layout table is not an input",
			[]string{sourceNode, sinkNode("orders", "unknown")},
			[]string{"/nodes/1/properties/layout/rows/0/blocks/0/table unknown_table"},
		},
		{
			"duplicate id",
			[]string{sourceNode, sourceNode, sinkNode("orders", "orders")},
			[]string{"/nodes/1/id duplicate_node_id"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, got := dsl.Validate(
				reportDocument(tc.nodes...),
				dsl.ValidationContext{},
			)
			require.False(t, got.Valid)
			require.False(t, got.Truncated)
			require.Equal(t, tc.want, fieldKeys(got.Fields))
		})
	}
}

func TestValidateDeliveryFormats(t *testing.T) {
	t.Parallel()

	html := sinkNode("orders", "orders")
	csv := strings.NewReplacer(`"id": "report"`, `"id": "report_csv"`, `["html"]`, `["csv"]`).
		Replace(html)
	withRecipients := func(nodes ...string) []byte {
		doc := reportDocument(nodes...)

		return append(doc[:len(doc)-1], `,"recipients":["finance"]}`...)
	}

	for _, tc := range []struct {
		name string
		raw  []byte
		want []string
	}{
		{"html with recipients", withRecipients(sourceNode, html), []string{"/recipients nothing_to_deliver"}},
		{"dashboard without recipients", reportDocument(sourceNode, html), []string{}},
		{"csv in another output", withRecipients(sourceNode, html, csv), []string{}},
		{"invalid layout", withRecipients(sourceNode, sinkNode("orders", "unknown")), []string{"/nodes/1/properties/layout/rows/0/blocks/0/table unknown_table"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, got := dsl.Validate(tc.raw, dsl.ValidationContext{})
			require.Equal(t, len(tc.want) == 0, got.Valid)
			require.Equal(t, tc.want, fieldKeys(got.Fields))
		})
	}
}

func TestValidateConnections(t *testing.T) {
	t.Parallel()

	ctx := dsl.ValidationContext{
		ConnectionKinds: func(name string) []connection.Kind {
			switch name {
			case "orders_db":
				return []connection.Kind{connection.Zabbix}
			case "default":
				return []connection.Kind{connection.AppMetrica, connection.Jira}
			default:
				return nil
			}
		},
	}

	_, got := dsl.Validate(
		reportDocument(sourceNode, sinkNode("orders", "orders")),
		ctx,
	)
	require.Equal(
		t,
		[]string{"/nodes/0/connection connection_kind_mismatch"},
		fieldKeys(got.Fields),
	)

	const jira = `{"id":"orders","component":"src.jira","properties":{"card_uuid":"project=ORDERS"}}`

	_, got = dsl.Validate(
		reportDocument(jira, sinkNode("orders", "orders")),
		ctx,
	)
	require.Equal(
		t,
		dsl.ValidationResult{Valid: true, Fields: []dsl.FieldError{}},
		got,
	)
}

func TestValidateHTTPConnectionChoice(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		fields string
		valid  bool
	}{
		{`"properties": {"card_uuid":"https://example.test/data"}`, true},
		{`"connection":"data", "properties":{}`, true},
		{`"properties":{}`, false},
		{`"connection":"data", "properties":{"card_uuid":"https://example.test/data"}`, false},
	} {
		http := `{"id":"orders","component":"src.http",` + tc.fields + `}`
		_, got := dsl.Validate(
			reportDocument(http, sinkNode("orders", "orders")),
			dsl.ValidationContext{},
		)
		require.Equal(t, tc.valid, got.Valid, tc.fields)

		if !tc.valid {
			require.Equal(
				t,
				[]string{"/nodes/0/connection connection_choice"},
				fieldKeys(got.Fields),
			)
		}
	}
}

func TestValidateUsesDeclaredLuaTables(t *testing.T) {
	t.Parallel()

	const lua = `{
		"id":"a","component":"xf.lua","inputs":["orders"],
		"properties":{"script":"return {}", "outputs":[{"name":"Продажи за день"}]}
	}`

	raw := reportDocument(sourceNode, lua, sinkNode("a", "Продажи за день"))
	_, got := dsl.Validate(raw, dsl.ValidationContext{})
	require.Equal(
		t,
		dsl.ValidationResult{Valid: true, Fields: []dsl.FieldError{}},
		got,
	)
}

func TestValidateLuaOutputNames(t *testing.T) {
	t.Parallel()

	const lua = `{"id":"a","component":"xf.lua","inputs":["orders"],
		"properties":{"script":"return {}", "outputs":[{"name":"summary"},{"name":"summary"}]}}`

	for _, sink := range []string{sinkNode("orders", "orders"), sinkNode("a", "summary")} {
		_, got := dsl.Validate(
			reportDocument(sourceNode, sink, lua),
			dsl.ValidationContext{},
		)
		require.Equal(
			t,
			[]string{"/nodes/2/properties/outputs/1/name table_name_conflict"},
			fieldKeys(got.Fields),
		)
	}

	fixed := strings.Replace(lua, "summary", "details", 1)
	other := strings.Replace(fixed, `"id":"a"`, `"id":"b"`, 1)
	_, got := dsl.Validate(
		reportDocument(sourceNode, fixed, other, sinkNode("a", "summary")),
		dsl.ValidationContext{},
	)
	require.True(t, got.Valid, got.Fields)
}

func TestValidateSortsAndLimitsErrors(t *testing.T) {
	t.Parallel()

	nodes := append(
		make([]string, 0, 103),
		sourceNode,
		sinkNode("orders", "orders"),
	)
	for i := range 101 {
		nodes = append(nodes, fmt.Sprintf(`{
			"id":"a%d", "component":"xf.sql", "inputs":["missing"],
			"properties":{"sql":"select 1"}
		}`, i))
	}

	_, got := dsl.Validate(reportDocument(nodes...), dsl.ValidationContext{})
	require.False(t, got.Valid)
	require.True(t, got.Truncated)
	require.Len(t, got.Fields, 100)
	require.IsIncreasing(t, fieldKeys(got.Fields))
}

func TestValidateHTTPUnknownOption(t *testing.T) {
	source := `{"id":"data","component":"src.http","properties":{"card_uuid":"https://example.test/data","options":{"fromat":"csv"}}}`
	_, got := dsl.Validate(
		reportDocument(source, sinkNode("data", "data")),
		dsl.ValidationContext{},
	)
	require.False(t, got.Valid)
	require.Contains(
		t,
		fieldKeys(got.Fields),
		"/nodes/0/properties/options/fromat unknown_field",
	)
}

func TestHTTPOptionPaths(t *testing.T) {
	t.Parallel()

	for options, field := range map[string]string{
		`{"timeout":"30"}`:  "timeout",
		`{"timeout":"0s"}`:  "timeout",
		`{"timeout":"-1s"}`: "timeout",
		`{"headers":{"X-Review":"private","x-review":"other"}}`: "headers/x-review",
		`{"headers":{"X~A/B":"private","x~a/b":"other"}}`:       "headers/x~0a~1b",
	} {
		source := `{"id":"data","component":"src.http","properties":{"card_uuid":"https://example.test/data","options":` + options + `}}`
		_, got := dsl.Validate(
			reportDocument(source, sinkNode("data", "data")),
			dsl.ValidationContext{},
		)
		require.False(t, got.Valid)
		require.Contains(
			t,
			fieldKeys(got.Fields),
			"/nodes/0/properties/options/"+field+" invalid_options",
		)
		require.NotContains(t, fmt.Sprint(got.Fields), "private")
	}
}

// № 037 @D11.01.1.
func TestFieldListInputs(t *testing.T) {
	t.Parallel()

	const (
		node     = `{"id":"pick","component":"%s","inputs":["a"],"properties":{"table":"archived","fields":["id"]}}`
		lua      = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}"}}`
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"orders"},{"name":"archived"}]}}`
		check    = `{"id":"a","component":"qa.assert","inputs":["orders"],"properties":{"sql":"select 1"}}`
	)

	for _, name := range []string{"xf.project", "xf.dropcol", "xf.reorder"} {
		pick := fmt.Sprintf(node, name)
		for _, input := range []string{lua, declared} {
			_, result := dsl.Validate(
				reportDocument(
					sourceNode,
					input,
					pick,
					sinkNode("pick", "pick"),
				),
				dsl.ValidationContext{},
			)
			require.True(t, result.Valid, result.Fields)
		}

		for _, tc := range []struct{ input, old, newValue, want string }{
			{check, "", "", "properties/table unknown_table"},
			{strings.Replace(lua, `"script"`, `"outputs":[],"script"`, 1), "", "", "properties/table unknown_table"},
			{declared, "archived", "Archived", "properties/table unknown_table"},
			{declared, `["a"]`, `["missing"]`, "inputs/0 unknown_input"},
			{declared, `["a"]`, `[]`, "inputs input_count"},
			{declared, `["a"]`, `["orders","a"]`, "inputs input_count"},
			{declared, `["id"]`, `["id","id"]`, "properties/fields/1 duplicate_reference"},
			{declared, `["id"]`, `[1]`, "properties/fields/0 invalid_schema"},
			{declared, `["id"]`, `[]`, "properties/fields invalid_schema"},
			{declared, `"fields"`, `"extra":1,"fields"`, "properties/extra unknown_field"},
		} {
			raw := reportDocument(
				sourceNode,
				tc.input,
				strings.Replace(pick, tc.old, tc.newValue, 1),
				sinkNode("pick", "pick"),
			)
			_, result := dsl.Validate(raw, dsl.ValidationContext{})
			require.Equal(
				t,
				[]string{"/nodes/2/" + tc.want},
				fieldKeys(result.Fields),
			)
		}
	}

	wrong := strings.Replace(
		fmt.Sprintf(node, "xf.project"),
		`["a"]`,
		`["orders"]`,
		1,
	)
	raw := reportDocument(sourceNode, wrong, declared, sinkNode("pick", "pick"))
	_, full := dsl.Validate(raw, dsl.ValidationContext{})
	projected, _, _ := dsl.PreviewBranch(raw, "pick")
	_, branch := dsl.ValidateBranch(projected)

	for _, result := range []dsl.ValidationResult{full, branch} {
		require.Equal(
			t,
			[]string{"/nodes/1/properties/table unknown_table"},
			fieldKeys(result.Fields),
		)
	}
}

// № 037 @D11.01.2.
func TestRename(t *testing.T) {
	t.Parallel()

	const (
		rename   = `{"id":"pick","component":"xf.rename","inputs":["a"],"properties":{"table":"archived","mapping":[{"from":"a","to":"b"},{"from":"b","to":"a"}]}}`
		lua      = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}"}}`
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"archived"}]}}`
	)

	for _, input := range []string{lua, declared} {
		raw := reportDocument(
			sourceNode,
			input,
			rename,
			sinkNode("pick", "pick"),
		)
		_, result := dsl.Validate(raw, dsl.ValidationContext{})
		require.True(t, result.Valid, result.Fields)
	}

	for _, tc := range []struct{ input, old, newValue, want string }{
		{declared, "archived", "Archived", "properties/table unknown_table"},
		{declared, `["a"]`, `[]`, "inputs input_count"},
		{declared, `["a"]`, `["orders","a"]`, "inputs input_count"},
		{lua, `"from":"b"`, `"from":"a"`, "properties/mapping/1/from duplicate_reference"},
		{declared, `"to":"a"`, `"to":"b"`, "properties/mapping/1/to duplicate_reference"},
		{declared, `"from":"a"`, `"from":1`, "properties/mapping/0/from invalid_schema"},
		{declared, `"to":"a"`, `"to":""`, "properties/mapping/1/to invalid_schema"},
		{declared, `{"from":"a","to":"b"},{"from":"b","to":"a"}`, "", "properties/mapping invalid_schema"},
		{declared, `"mapping"`, `"mappingFile":"a.csv","mapping"`, "properties/mappingFile unknown_field"},
		{declared, `"from":"a"`, `"extra":1,"from":"a"`, "properties/mapping/0/extra unknown_field"},
	} {
		raw := reportDocument(
			sourceNode,
			tc.input,
			strings.Replace(rename, tc.old, tc.newValue, 1),
			sinkNode("pick", "pick"),
		)
		_, result := dsl.Validate(raw, dsl.ValidationContext{})
		require.Equal(
			t,
			[]string{"/nodes/2/" + tc.want},
			fieldKeys(result.Fields),
		)
	}
}

// № 037 @D11.02.1.
func TestCast(t *testing.T) {
	t.Parallel()

	const (
		cast     = `{"id":"pick","component":"xf.cast","inputs":["a"],"properties":{"table":"archived","on_error":"fail","casts":[{"column":"day","target_type":"date","format":"%d/%m/%Y","on_error":"null"},{"column":"id","target_type":"int64","rounding":"half_even"}]}}`
		lua      = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}"}}`
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"archived"}]}}`
		check    = `{"id":"a","component":"qa.assert","inputs":["orders"],"properties":{"sql":"select 1"}}`
	)

	for _, tc := range []struct{ input, old, replacement, want string }{
		{lua, "", "", ""},
		{declared, "", "", ""},
		{check, "", "", "table unknown_table"},
		{declared, "archived", "Archived", "table unknown_table"},
		{lua, `"column":"id"`, `"column":"day"`, "casts/1/column duplicate_reference"},
		{declared, "int64", "string", "casts/1/rounding invalid_schema"},
		{lua, `"rounding":"half_even"`, `"format":"%Y"`, "casts/1/format invalid_schema"},
		{declared, "int64", "variant", "casts/1/target_type invalid_schema"},
		{declared, "fail", "skip", "on_error invalid_schema"},
		{declared, `"casts"`, `"sql":"select 1","casts"`, "sql unknown_field"},
	} {
		node := strings.Replace(cast, tc.old, tc.replacement, 1)
		raw := reportDocument(
			sourceNode,
			tc.input,
			node,
			sinkNode("pick", "pick"),
		)
		_, full := dsl.Validate(raw, dsl.ValidationContext{})
		projected, _, _ := dsl.PreviewBranch(raw, "pick")
		_, branch := dsl.ValidateBranch(projected)

		for _, result := range []dsl.ValidationResult{full, branch} {
			if tc.want == "" {
				require.True(t, result.Valid, result.Fields)

				continue
			}

			require.Equal(
				t,
				[]string{"/nodes/2/properties/" + tc.want},
				fieldKeys(result.Fields),
			)
		}
	}
}

// № 037 @D11.02.2 @D11.14.3.
func TestFieldExpressions(t *testing.T) {
	t.Parallel()

	const (
		lua      = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}"}}`
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"archived"}]}}`
		check    = `{"id":"a","component":"qa.assert","inputs":["orders"],"properties":{"sql":"select 1"}}`
		count    = `{"id":"pick","component":"xf.count","inputs":["a"],"properties":{"table":"archived"}}`
		metrics  = `{"func":"count","output":"rows"},{"func":"sum","column":"amount","output":"total"}`
		group    = `{"id":"pick","component":"xf.groupby","inputs":["a"],"properties":{"table":"archived","group_by":["region"],"aggregations":[` + metrics + `]}}`
		regex    = `{"id":"pick","component":"xf.regex.match","inputs":["a"],"properties":{"table":"archived","column":"tags","pattern":"%","output_column":"found"}}`
		replace  = `{"id":"pick","component":"xf.text.replace","inputs":["a"],"properties":{"table":"archived","column":"tags","search":" ","replacement":"!","output_column":"clean"}}`
		match    = `{"id":"pick","component":"xf.text.match","inputs":["a"],"properties":{"table":"archived","column":"tags","needle":" ","mode":"starts_with","output_column":"found"}}`
		repeat   = `{"id":"pick","component":"xf.text.repeat","inputs":["a"],"properties":{"table":"archived","column":"body","count":0,"output_column":"repeated"}}`
		dateAdd  = `{"id":"pick","component":"xf.dt.add","inputs":["a"],"properties":{"table":"archived","column":"day","unit":"week","amount":-1}}`
		dateDiff = `{"id":"pick","component":"xf.dt.diff","inputs":["a"],"properties":{"table":"archived","start_column":"opened","end_column":"closed","unit":"week"}}`
		datePart = `{"id":"pick","component":"xf.dt.extract","inputs":["a"],"properties":{"table":"archived","column":"day","unit":"week"}}`
		bucket   = `{"id":"pick","component":"xf.num.bucketize","inputs":["a"],"properties":{"table":"archived","column":"age","output_column":"group_name","bounds":"18,65"}}`
		numPower = `{"id":"pick","component":"xf.num.power","inputs":["a"],"properties":{"table":"archived","column":"amount","exponent":0.5,"output_column":"score"}}`
		numLog   = `{"id":"pick","component":"xf.num.log","inputs":["a"],"properties":{"table":"archived","column":"amount","base":0.5,"output_column":"score"}}`
		numAbs   = `{"id":"pick","component":"xf.num.abs","inputs":["a"],"properties":{"table":"archived","column":"delta","output_column":"magnitude"}}`
		numSqrt  = `{"id":"pick","component":"xf.num.sqrt","inputs":["a"],"properties":{"table":"archived","column":"area","output_column":"side"}}`
		numMod   = `{"id":"pick","component":"xf.num.mod","inputs":["a"],"properties":{"table":"archived","column":"amount","divisor":"-2.5","on_precision_loss":"round","output_column":"rest"}}`
		numRound = `{"id":"pick","component":"xf.num.round","inputs":["a"],"properties":{"table":"archived","column":"amount","decimals":-18,"output_column":"rounded"}}`
		dtEpoch  = `{"id":"pick","component":"xf.dt.epoch","inputs":["a"],"properties":{"table":"archived","column":"sec","mode":"from"}}`
		dtNow    = `{"id":"pick","component":"xf.dt.now","inputs":["a"],"properties":{"table":"archived","column":"loaded_at"}}`
		dtBin    = `{"id":"pick","component":"xf.dt.bin","inputs":["a"],"properties":{"table":"archived","column":"day","count":7,"unit":"hour"}}`
		dtZone   = `{"id":"pick","component":"xf.dt.tz","inputs":["a"],"properties":{"table":"archived","column":"day","timezone":"Europe/Moscow"}}`
		dtTrunc  = `{"id":"pick","component":"xf.dt.trunc","inputs":["a"],"properties":{"table":"archived","column":"day","unit":"week"}}`
		dtFormat = `{"id":"pick","component":"xf.dt.format","inputs":["a"],"properties":{"table":"archived","column":"day","format":"%d.%m.%Y"}}`
		parse    = `{"id":"pick","component":"xf.dt.parse","inputs":["a"],"properties":{"table":"archived","column":"body","format":"%d.%m.%Y","output_column":"result"}}`
		slug     = `{"id":"pick","component":"xf.text.slug","inputs":["a"],"properties":{"table":"archived","column":"body","output_column":"result"}}`
		parts    = `{"id":"pick","component":"xf.text.tocolumns","inputs":["a"],"properties":{"table":"archived","column":"body","delimiter":" ","output_columns":"lat, lon","drop_source":true}}`
		strip    = `{"id":"pick","component":"xf.text.strip_html","inputs":["a"],"properties":{"table":"archived","column":"body","output_column":"result"}}`
		reverse  = `{"id":"pick","component":"xf.text.reverse","inputs":["a"],"properties":{"table":"archived","column":"body","output_column":"reversed"}}`
		padding  = `{"id":"pick","component":"xf.text.padding","inputs":["a"],"properties":{"table":"archived","column":"body","length":4,"side":"right","fill":" ","output_column":"padded"}}`
		base64   = `{"id":"pick","component":"xf.text.base64","inputs":["a"],"properties":{"table":"archived","column":"body","mode":"decode","output_column":"original"}}`
		similar  = `{"id":"pick","component":"xf.text.similarity","inputs":["a"],"properties":{"table":"archived","left_column":"lhs","right_column":"rhs","algorithm":"jaccard","output_column":"score"}}`
		urlNode  = `{"id":"pick","component":"xf.url.parse","inputs":["a"],"properties":{"table":"archived","column":"url","kind":"path","output_column":"page"}}`
		hashNode = `{"id":"pick","component":"xf.hash","inputs":["a"],"properties":{"table":"archived","column":"tags","algorithm":"sha256","output_column":"digest"}}`
		fmtNode  = `{"id":"pick","component":"xf.format","inputs":["a"],"properties":{"table":"archived","column":"tags","pattern":"%04d"}}`
		concat   = `{"id":"pick","component":"xf.concat","inputs":["a"],"properties":{"table":"archived","column":"tags","suffix":" "}}`
		sub      = `{"id":"pick","component":"xf.substring","inputs":["a"],"properties":{"table":"archived","column":"tags","start":2,"length":-1}}`
		split    = `{"id":"pick","component":"xf.split","inputs":["a"],"properties":{"table":"archived","column":"tags","separator":" ","output_column":"parts"}}`
		sessions = `{"id":"pick","component":"xf.sessionize","inputs":["a"],"properties":{"table":"archived","time_column":"ts","gap":0.5,"gap_unit":"hours","group_by":["client"]}}`
		lag      = `{"id":"pick","component":"xf.lag","inputs":["a"],"properties":{"table":"archived","column":"amount","offset":0,"output_column":"prev","order_by":[{"column":"day"}],"group_by":["region"]}}`
		quantile = `{"id":"pick","component":"xf.approx.quantile","inputs":["a"],"properties":{"table":"archived","column":"amount","quantile":0.95,"output_column":"p95","group_by":["region"]}}`
		aggwin   = `{"id":"pick","component":"xf.aggwin","inputs":["a"],"properties":{"table":"archived","column":"amount","func":"sum","output_column":"total","group_by":["region"]}}`
		ordered  = `{"id":"pick","component":"xf.sort","inputs":["a"],"properties":{"table":"archived","order_by":[{"column":"id","direction":"asc","nulls":"last"}]}}`
		first    = `{"id":"pick","component":"xf.topn","inputs":["a"],"properties":{"table":"archived","count":10}}`
		forward  = `{"id":"pick","component":"xf.fill_forward","inputs":["a"],"properties":{"table":"archived","column":"v","group_by":["sensor"],"order_by":[{"column":"t"}]}}`
		constant = `{"id":"pick","component":"xf.fill_constant","inputs":["a"],"properties":{"table":"archived","column":"v","value":""}}`
		rank     = `{"id":"pick","component":"xf.rank.filter","inputs":["a"],"properties":{"table":"archived","group_by":["region"],"count":2e0,"order_by":[{"column":"amount"}]}}`
		sample   = `{"id":"pick","component":"xf.sample","inputs":["a"],"properties":{"table":"archived","count":2.0,"seed":2e0}}`
		skip     = `{"id":"pick","component":"xf.skip","inputs":["a"],"properties":{"table":"archived","count":0}}`
		distinct = `{"id":"pick","component":"xf.distinct","inputs":["a"],"properties":{"table":"archived","columns":["client"],"order_by":["amount"]}}`
		filter   = `{"id":"pick","component":"xf.filter","inputs":["a"],"properties":{"table":"archived","mode":"reject","match":"any","conditions":[{"column":"id","op":"is_null"},{"column":"qty","op":"between","values":["1","2"]}]}}`
		compare  = `{"id":"pick","component":"xf.compare","inputs":["a"],"properties":{"table":"archived","left":"amount","op":"gt","right":"limit","column":"over"}}`
		uuid     = `{"id":"pick","component":"xf.uuid","inputs":["a"],"properties":{"table":"archived","column":"event_id"}}`
		key      = `{"id":"pick","component":"xf.surrogatekey","inputs":["a"],"properties":{"table":"archived","column":"sk","fields":["id","day"]}}`
		field    = `{"column":"id"}`
		value    = `{"type":"decimal","value":"1.23445"}`
		node     = `{"id":"pick","component":"xf.%s","inputs":["a"],"properties":{"table":"archived","column":"total","target_type":"decimal","rounding":"half_even","on_error":"fail",%s}}`
	)

	rewrite := strings.Replace(regex, "xf.regex.match", "xf.regex", 1)
	withReplacement := func(replacement string) string {
		return strings.Replace(
			rewrite,
			`"%"`,
			`"(A)(B)","replacement":"`+replacement+`"`,
			1,
		)
	}
	extract := strings.NewReplacer("xf.regex.match", "xf.regex.extract", "%", "(A)(B)").
		Replace(regex)
	groups := func(settings string) string {
		return strings.Replace(
			extract,
			`"output_column"`,
			settings+`,"output_column"`,
			1,
		)
	}
	rollup := strings.Replace(group, "xf.groupby", "xf.rollup", 1)
	cube := strings.Replace(group, "xf.groupby", "xf.cube", 1)
	cumulative := strings.Replace(aggwin, "xf.aggwin", "xf.cumulative", 1)
	running := strings.Replace(
		cumulative,
		`"group_by"`,
		`"order_by":[{"column":"day"}],"group_by"`,
		1,
	)

	plus := func(left, right string) string {
		return `{"op":"add","left":` + left + `,"right":` + right + `}`
	}
	add := func(expr string) string { return fmt.Sprintf(node, "addcol", `"expression":`+expr) }
	fill := func(list string) string { return fmt.Sprintf(node, "coalesce", `"values":[`+list+`]`) }
	deep, wide := field, field

	for range 8 {
		deep = plus(deep, field)
	}

	for range 5 {
		wide = plus(wide, wide)
	}

	for _, tc := range []struct{ input, node, want string }{
		// № 037 @D11.13.3.
		{declared, fmtNode, ""},
		{lua, strings.Replace(fmtNode, "%04d", "%% 100% done %1024.1024f", 1), ""},
		{lua, strings.Replace(fmtNode, "%04d", strings.Repeat("я", 2048), 1), ""},
		{lua, strings.Replace(fmtNode, "%04d", strings.Repeat("я", 2048)+"!", 1), "pattern invalid_schema"},
		{lua, strings.Replace(fmtNode, "%04d", "%s%d", 1), "pattern invalid_schema"},
		{lua, strings.Replace(fmtNode, "%04d", "%1025s", 1), "pattern invalid_schema"},
		{lua, strings.Replace(fmtNode, "%04d", "%.1025f", 1), "pattern invalid_schema"},
		{lua, strings.Replace(fmtNode, "%04d", "%99999999999999999999999d", 1), "pattern invalid_schema"},
		{lua, strings.Replace(fmtNode, "%04d", `\u0000`, 1), "pattern invalid_schema"},
		{lua, strings.Replace(fmtNode, "pattern", "replacement", 1), "replacement unknown_field"},
		{declared, strings.Replace(fmtNode, "archived", "orders", 1), "table unknown_table"},
		// № 037 @D11.14.5.
		{declared, rewrite, ""},
		{check, rewrite, "table unknown_table"},
		{lua, strings.Replace(rewrite, "archived", " ", 1), "table invalid_schema"},
		{lua, strings.Replace(rewrite, "tags", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(rewrite, "found", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(rewrite, "%", "", 1), "pattern invalid_schema"},
		{lua, strings.Replace(rewrite, "%", ` \n `, 1), ""},
		{lua, strings.Replace(rewrite, "%", "[private-marker", 1), "pattern invalid_schema"},
		{lua, strings.Replace(rewrite, "%", `x\u0000`, 1), "pattern invalid_schema"},
		{lua, strings.Replace(rewrite, "%", strings.Repeat("я", 1024), 1), ""},
		{lua, strings.Replace(rewrite, "%", strings.Repeat("я", 1025), 1), "pattern invalid_schema"},
		{lua, withReplacement(""), ""},
		{lua, withReplacement(" "), ""},
		{lua, withReplacement(` \n \\2/\\1 \\0 \\10 \\\\9 $3`), ""},
		{lua, withReplacement(`private-marker\\3`), "replacement invalid_schema"},
		{lua, withReplacement(`private-marker\\n`), "replacement invalid_schema"},
		{lua, withReplacement(`private-marker\\`), "replacement invalid_schema"},
		{lua, withReplacement(`x\u0000`), "replacement invalid_schema"},
		{lua, withReplacement(strings.Repeat("я", 1024)), ""},
		{lua, withReplacement(strings.Repeat("я", 1025)), "replacement invalid_schema"},
		// № 037 @D11.14.4.
		{declared, extract, ""},
		{check, extract, "table unknown_table"},
		{lua, groups(`"group_index":2e0`), ""},
		{lua, groups(`"group_index":3`), "group_index invalid_schema"},
		{lua, groups(`"group_index":9,"group_names":" kind , num "`), ""},
		{lua, groups(`"group_names":"a,A"`), "group_names invalid_schema"},
		{lua, groups(`"group_names":"a, "`), "group_names invalid_schema"},
		{lua, groups(`"group_names":"a,b,c"`), "group_names invalid_schema"},
		{lua, groups(`"group_names":"я"`), ""},
		{lua, groups(`"group_names":""`), "group_names invalid_schema"},
		{lua, groups(`"group_names":"x\u0000"`), "group_names invalid_schema"},
		{lua, groups(`"group_names":"` + strings.Repeat("я", 1024) + `"`), ""},
		{lua, groups(`"group_names":"` + strings.Repeat("я", 1025) + `"`), "group_names invalid_schema"},
		{lua, strings.Replace(extract, "(A)(B)", "[private-marker", 1), "pattern invalid_schema"},
		{lua, strings.Replace(extract, "(A)(B)", ` A\n `, 1), ""},
		{lua, strings.Replace(extract, "(A)(B)", `x\u0000`, 1), "pattern invalid_schema"},
		{lua, strings.Replace(extract, "(A)(B)", "", 1), "pattern invalid_schema"},
		{lua, strings.Replace(extract, "(A)(B)", "%", 1), ""},
		{lua, strings.Replace(extract, "(A)(B)", strings.Repeat("я", 1024), 1), ""},
		{lua, strings.Replace(extract, "(A)(B)", strings.Repeat("я", 1025), 1), "pattern invalid_schema"},
		// № 037 @D11.14.3.
		{declared, regex, ""},
		{lua, strings.Replace(regex, "%", " ", 1), ""},
		{lua, strings.Replace(regex, "%", ` (?i)A\\d+\n `, 1), ""},
		{lua, strings.Replace(regex, "%", strings.Repeat("🌐", 1024), 1), ""},
		{lua, strings.Replace(regex, "%", strings.Repeat("🌐", 1025), 1), "pattern invalid_schema"},
		{lua, strings.Replace(regex, "%", "", 1), "pattern invalid_schema"},
		{lua, strings.Replace(regex, "%", `x\u0000`, 1), "pattern invalid_schema"},
		{lua, strings.Replace(regex, "%", "[private-marker", 1), "pattern invalid_schema"},
		{lua, strings.Replace(regex, "%", `(x)\\1`, 1), "pattern invalid_schema"},
		{lua, strings.Replace(regex, `"%"`, "1", 1), "pattern invalid_schema"},
		{lua, strings.Replace(regex, `"pattern":"%",`, "", 1), "pattern required_field"},
		{declared, strings.Replace(regex, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(regex, "tags", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(regex, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(regex, "found", `x\u0000`, 1), "output_column invalid_schema"},

		// № 037 @D11.14.2.
		{declared, replace, ""},
		{lua, strings.Replace(replace, `"replacement":"!",`, "", 1), ""},
		{lua, strings.Replace(replace, "!", ` \n `, 1), ""},
		{lua, strings.Replace(replace, "!", "", 1), ""},
		{lua, strings.Replace(replace, `"search":" ",`, "", 1), "search required_field"},
		{lua, strings.Replace(replace, " ", "", 1), "search invalid_schema"},
		{lua, strings.Replace(replace, " ", `\u0000`, 1), "search invalid_schema"},
		{lua, strings.Replace(replace, "!", `\u0000`, 1), "replacement invalid_schema"},
		{lua, strings.Replace(replace, `"!"`, "1", 1), "replacement invalid_schema"},
		{lua, strings.Replace(replace, " ", strings.Repeat("🌐", 1024), 1), ""},
		{lua, strings.Replace(replace, "!", strings.Repeat("🌐", 1024), 1), ""},
		{lua, strings.Replace(replace, " ", strings.Repeat("🌐", 1025), 1), "search invalid_schema"},
		{lua, strings.Replace(replace, "!", strings.Repeat("🌐", 1025), 1), "replacement invalid_schema"},
		{declared, strings.Replace(replace, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(replace, "tags", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(replace, "tags", `x\u0000`, 1), "column invalid_schema"},
		{lua, strings.Replace(replace, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(replace, "clean", `x\u0000`, 1), "output_column invalid_schema"},
		// № 037 @D11.14.1.
		{declared, match, ""},
		{lua, strings.Replace(match, `" "`, `" \n "`, 1), ""},
		{lua, strings.Replace(match, " ", strings.Repeat("🌐", 1024), 1), ""},
		{lua, strings.Replace(match, " ", strings.Repeat("🌐", 1025), 1), "needle invalid_schema"},
		{lua, strings.Replace(match, " ", "", 1), "needle invalid_schema"},
		{lua, strings.Replace(match, " ", `x\u0000`, 1), "needle invalid_schema"},
		{lua, strings.Replace(match, `" "`, "1", 1), "needle invalid_schema"},
		{lua, strings.Replace(match, `"needle":" ",`, "", 1), "needle required_field"},
		{lua, strings.Replace(match, "starts_with", "", 1), "mode invalid_schema"},
		{lua, strings.Replace(match, "starts_with", "regex", 1), "mode invalid_schema"},
		{declared, strings.Replace(match, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(match, "tags", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(match, "found", `x\u0000`, 1), "output_column invalid_schema"},
		// № 037 @D11.15.6.
		{declared, repeat, ""},
		{lua, strings.Replace(repeat, `,"count":0,"output_column":"repeated"`, "", 1), ""},
		{declared, strings.Replace(repeat, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(repeat, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(repeat, `"column":"body",`, "", 1), "column required_field"},
		{lua, strings.Replace(repeat, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(repeat, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(repeat, "repeated", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(repeat, "0", "1048576", 1), ""},
		{lua, strings.Replace(repeat, "0", "1048577", 1), "count invalid_schema"},
		{lua, strings.Replace(repeat, "0", "-1", 1), "count invalid_schema"},
		{lua, strings.Replace(repeat, "0", "0.5", 1), "count invalid_schema"},
		{lua, strings.Replace(repeat, "0", "null", 1), "count invalid_schema"},
		{lua, strings.Replace(repeat, "0", `"private-marker"`, 1), "count invalid_schema"},
		{lua, strings.Replace(repeat, "count", "extra", 1), "extra unknown_field"},
		// № 037 @D11.17.5.
		{declared, numPower, ""},
		{declared, strings.Replace(numPower, `,"exponent":0.5,"output_column":"score"`, "", 1), ""},
		{declared, strings.Replace(numPower, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(numPower, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(numPower, `"column":"amount",`, "", 1), "column required_field"},
		{lua, strings.Replace(numPower, "amount", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(numPower, "score", " ", 1), "output_column invalid_schema"},
		{declared, strings.Replace(numPower, "0.5", "0", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "0e-400", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "-0.00E+10", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "5e-324", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "-2", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "1e-20", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "1.0000000000000002", 1), ""},
		{declared, strings.Replace(numPower, "0.5", "null", 1), "exponent invalid_schema"},
		{declared, strings.Replace(numPower, "0.5", `"2"`, 1), "exponent invalid_schema"},
		{declared, strings.Replace(numPower, "0.5", "true", 1), "exponent invalid_schema"},
		{declared, strings.Replace(numPower, "0.5", "1e400", 1), "exponent invalid_schema"},
		{declared, strings.Replace(numPower, "0.5", "1e-400", 1), "exponent invalid_schema"},
		{declared, strings.Replace(numPower, "0.5", "-1E-400", 1), "exponent invalid_schema"},
		// № 037 @D11.17.4.
		{declared, numLog, ""},
		{declared, strings.Replace(numLog, `,"base":0.5,"output_column":"score"`, "", 1), ""},
		{declared, strings.Replace(numLog, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(numLog, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(numLog, `"column":"amount",`, "", 1), "column required_field"},
		{lua, strings.Replace(numLog, "amount", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(numLog, "score", " ", 1), "output_column invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `2`, 1), ""},
		{declared, strings.Replace(numLog, "0.5", `10`, 1), ""},
		{declared, strings.Replace(numLog, "0.5", `1e-20`, 1), ""},
		{declared, strings.Replace(numLog, "0.5", `1.0000000000000002`, 1), ""},
		{declared, strings.Replace(numLog, "0.5", `5e-324`, 1), ""},
		{declared, strings.Replace(numLog, "0.5", `1.7976931348623157e308`, 1), ""},
		{declared, strings.Replace(numLog, "0.5", `null`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `"2"`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `true`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `0`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `-1`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `1`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `1.00000000000000001`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `1e-400`, 1), "base invalid_schema"},
		{declared, strings.Replace(numLog, "0.5", `1e400`, 1), "base invalid_schema"},
		// № 037 @D11.17.3.
		{declared, numAbs, ""},
		{declared, strings.Replace(numAbs, `,"output_column":"magnitude"`, "", 1), ""},
		{declared, strings.Replace(numAbs, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(numAbs, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(numAbs, `"column":"delta",`, "", 1), "column required_field"},
		{lua, strings.Replace(numAbs, "delta", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(numAbs, "magnitude", " ", 1), "output_column invalid_schema"},

		// № 037 @D11.17.7.
		{declared, bucket, ""},
		{lua, strings.Replace(bucket, `,"bounds":"18,65"`, "", 1), ""},
		{declared, strings.Replace(bucket, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(bucket, "age", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(bucket, "group_name", " ", 1), "output_column invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"low":0,"high":100,"buckets":4`, 1), ""},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":" 18, 65 ","labels":"a,b,c"`, 1), ""},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"low":100`, 1), "high invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"high":-1`, 1), "high invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"low":1e-400`, 1), "low invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"high":1e400`, 1), "high invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"low":1,"high":1.0000000000000002`, 1), "buckets invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"buckets":0`, 1), "buckets invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"buckets":101`, 1), "buckets invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"buckets":1.5`, 1), "buckets invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"18","low":0`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"18","buckets":10`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"labels":"a,b"`, 1), "labels invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"18","labels":"a"`, 1), "labels invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"18","labels":"a, "`, 1), "labels invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"18","labels":"a,b\u0000"`, 1), "labels invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"18,18"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"65,18"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"1,,2"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"1,b,2"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"0x1p0"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"NaN"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"Inf"`, 1), "bounds invalid_schema"},
		{declared, strings.Replace(bucket, `"bounds":"18,65"`, `"bounds":"1e-400"`, 1), "bounds invalid_schema"},

		{declared, numSqrt, ""},
		{declared, strings.Replace(numSqrt, `,"output_column":"side"`, "", 1), ""},
		{declared, strings.Replace(numSqrt, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(numSqrt, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(numSqrt, `"column":"area",`, "", 1), "column required_field"},
		{lua, strings.Replace(numSqrt, "area", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(numSqrt, "side", " ", 1), "output_column invalid_schema"},
		// № 037 @D11.17.2.
		{declared, numMod, ""},
		{declared, strings.Replace(numMod, `,"on_precision_loss":"round","output_column":"rest"`, "", 1), ""},
		{declared, strings.Replace(numMod, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(numMod, "amount", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(numMod, "rest", "  ", 1), "output_column invalid_schema"},
		{lua, strings.Replace(numMod, "round", "stop", 1), ""},
		{lua, strings.Replace(numMod, "round", "ignore", 1), "on_precision_loss invalid_schema"},
		{lua, strings.Replace(numMod, `"divisor":"-2.5",`, "", 1), "divisor required_field"},
		{lua, strings.Replace(numMod, `"-2.5"`, "3", 1), "divisor invalid_schema"},
		{lua, strings.Replace(numMod, "-2.5", "+3", 1), ""},
		{lua, strings.Replace(numMod, "-2.5", strings.Repeat("9", 38), 1), ""},
		{lua, strings.Replace(numMod, "-2.5", "-0."+strings.Repeat("9", 37), 1), ""},
		{lua, strings.Replace(numMod, "-2.5", strings.Repeat("9", 39), 1), "divisor invalid_schema"},
		{lua, strings.Replace(numMod, "-2.5", "-0.00", 1), "divisor invalid_schema"},
		{lua, strings.Replace(numMod, "-2.5", "0", 1), "divisor invalid_schema"},
		{lua, strings.Replace(numMod, "-2.5", "1e2", 1), "divisor invalid_schema"},
		{lua, strings.Replace(numMod, "-2.5", "2,5", 1), "divisor invalid_schema"},
		{lua, strings.Replace(numMod, "-2.5", "1+2", 1), "divisor invalid_schema"},
		// № 037 @D11.17.1.
		{declared, numRound, ""},
		{declared, strings.Replace(numRound, `,"decimals":-18,"output_column":"rounded"`, "", 1), ""},
		{declared, strings.Replace(numRound, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(numRound, "amount", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(numRound, "rounded", "  ", 1), "output_column invalid_schema"},
		{lua, strings.Replace(numRound, "-18", "18", 1), ""},
		{lua, strings.Replace(numRound, "-18", "-19", 1), "decimals invalid_schema"},
		{lua, strings.Replace(numRound, "-18", "19", 1), "decimals invalid_schema"},
		{lua, strings.Replace(numRound, "-18", "0.5", 1), "decimals invalid_schema"},
		{lua, strings.Replace(numRound, "-18", `"2"`, 1), "decimals invalid_schema"},
		// № 037 @D11.16.10.
		{declared, dtEpoch, ""},
		{declared, strings.Replace(dtEpoch, `,"mode":"from"`, "", 1), ""},
		{declared, strings.Replace(dtEpoch, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dtEpoch, "from", "to", 1), ""},
		{lua, strings.Replace(dtEpoch, "from", "milliseconds", 1), "mode invalid_schema"},
		{lua, strings.Replace(dtEpoch, "sec", "  ", 1), "column invalid_schema"},
		// № 037 @D11.16.9.
		{declared, dtNow, ""},
		{declared, strings.Replace(dtNow, "archived", "orders", 1), "table unknown_table"},
		{lua, dtNow, ""},
		{lua, strings.Replace(dtNow, "archived", "  ", 1), "table invalid_schema"},
		{lua, strings.Replace(dtNow, `,"column":"loaded_at"`, "", 1), "column required_field"},
		{lua, strings.Replace(dtNow, "loaded_at", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(dtNow, "loaded_at", `x\u0000y`, 1), "column invalid_schema"},
		{lua, strings.Replace(dtNow, `"column"`, `"output_column":"extra","column"`, 1), "output_column unknown_field"},
		// № 037 @D11.16.8.
		{declared, dtBin, ""},
		{declared, strings.Replace(dtBin, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dtBin, `"column":"day",`, "", 1), "column required_field"},
		{lua, strings.Replace(dtBin, "hour", "month", 1), "unit invalid_schema"},
		{lua, strings.Replace(dtBin, "7", "1", 1), ""},
		{lua, strings.Replace(dtBin, "7", "100000000", 1), ""},
		{lua, strings.Replace(dtBin, "7", "0", 1), "count invalid_schema"},
		{lua, strings.Replace(dtBin, "7", "-1", 1), "count invalid_schema"},
		{lua, strings.Replace(dtBin, "7", "1.5", 1), "count invalid_schema"},
		{lua, strings.Replace(dtBin, "7", "100000001", 1), "count invalid_schema"},
		// № 037 @D11.16.7.
		{declared, dtZone, ""},
		{lua, strings.Replace(dtZone, "Europe/Moscow", "UTC", 1), ""},
		{declared, strings.Replace(dtZone, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dtZone, `"column":"day",`, "", 1), "column required_field"},
		{lua, strings.Replace(dtZone, `,"timezone":"Europe/Moscow"`, "", 1), "timezone required_field"},
		{lua, strings.Replace(dtZone, "Europe/Moscow", "", 1), "timezone invalid_schema"},
		{lua, strings.Replace(dtZone, "Europe/Moscow", "Local", 1), "timezone invalid_schema"},
		{lua, strings.Replace(dtZone, "Europe/Moscow", "private-marker", 1), "timezone invalid_schema"},
		// № 037 @D11.16.6.
		{declared, dtTrunc, ""},
		{declared, strings.Replace(dtTrunc, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dtTrunc, `"column":"day",`, "", 1), "column required_field"},
		{lua, strings.Replace(dtTrunc, "week", "decade", 1), "unit invalid_schema"},
		// № 037 @D11.16.5.
		{declared, dateAdd, ""},
		{declared, strings.Replace(dateAdd, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dateAdd, `"column":"day",`, "", 1), "column required_field"},
		{lua, strings.Replace(dateAdd, "week", "epoch", 1), "unit invalid_schema"},
		{lua, strings.Replace(dateAdd, "-1", "0", 1), ""},
		{lua, strings.Replace(dateAdd, "-1", "2147483647", 1), ""},
		{lua, strings.Replace(dateAdd, "-1", "-2147483647", 1), ""},
		{lua, strings.Replace(dateAdd, "-1", "2147483648", 1), "amount invalid_schema"},
		{lua, strings.Replace(dateAdd, "-1", "-2147483648", 1), "amount invalid_schema"},
		{lua, strings.Replace(dateAdd, "-1", "0.5", 1), "amount invalid_schema"},
		// № 037 @D11.16.4.
		{declared, dateDiff, ""},
		{declared, strings.Replace(dateDiff, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dateDiff, "week", "decade", 1), "unit invalid_schema"},
		{lua, strings.Replace(dateDiff, `"start_column":"opened",`, "", 1), "start_column required_field"},
		{lua, strings.Replace(dateDiff, `"end_column":"closed",`, "", 1), "end_column required_field"},
		{lua, strings.Replace(dateDiff, "closed", `x\u0000`, 1), "end_column invalid_schema"},
		// № 037 @D11.16.3.
		{declared, datePart, ""},
		{declared, strings.Replace(datePart, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(datePart, "week", "decade", 1), "unit invalid_schema"},
		// № 037 @D11.16.1 @D11.16.2.
		{declared, dtFormat, ""},
		{declared, strings.Replace(dtFormat, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(dtFormat, "%d.%m.%Y", "%Q", 1), "format invalid_schema"},
		{declared, parse, ""},
		{lua, strings.Replace(parse, `,"format":"%d.%m.%Y","output_column":"result"`, "", 1), ""},
		{declared, strings.Replace(parse, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(parse, "%d.%m.%Y", "%Q", 1), "format invalid_schema"},
		{lua, strings.Replace(parse, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(parse, "result", `x\u0000`, 1), "output_column invalid_schema"},
		// № 037 @D11.15.7.
		{declared, slug, ""},
		{lua, strings.Replace(slug, `,"output_column":"result"`, "", 1), ""},
		{declared, strings.Replace(slug, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(slug, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(slug, `"column":"body",`, "", 1), "column required_field"},
		{lua, strings.Replace(slug, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(slug, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(slug, `"body"`, "120", 1), "column invalid_schema"},
		{lua, strings.Replace(slug, "result", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(slug, "output_column", "extra", 1), "extra unknown_field"},
		// № 037 @D11.15.9.
		{declared, parts, ""},
		{lua, strings.Replace(parts, "lat, lon", " я, Я ", 1), ""},
		{declared, strings.Replace(parts, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(parts, "archived", " ", 1), "table invalid_schema"},
		{lua, strings.Replace(parts, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(parts, `" "`, `""`, 1), "delimiter invalid_schema"},
		{lua, strings.Replace(parts, " ", `\u0000`, 1), "delimiter invalid_schema"},
		{lua, strings.Replace(parts, " ", strings.Repeat("я", 1024), 1), ""},
		{lua, strings.Replace(parts, " ", strings.Repeat("я", 1025), 1), "delimiter invalid_schema"},
		{lua, strings.Replace(parts, "lat, lon", "lat, LAT ", 1), "output_columns invalid_schema"},
		{lua, strings.Replace(parts, "lat, lon", "a, ,b", 1), "output_columns invalid_schema"},
		{lua, strings.Replace(parts, "lat, lon", `x\u0000`, 1), "output_columns invalid_schema"},
		{lua, strings.Replace(parts, "lat, lon", strings.Repeat("я", 1024), 1), ""},
		{lua, strings.Replace(parts, "lat, lon", strings.Repeat("я", 1025), 1), "output_columns invalid_schema"},
		{lua, strings.Replace(parts, "true", "1", 1), "drop_source invalid_schema"},
		{lua, strings.Replace(parts, "drop_source", "extra", 1), "extra unknown_field"},
		// № 037 @D11.15.8.
		{declared, strip, ""},
		{lua, strings.Replace(strip, `,"output_column":"result"`, "", 1), ""},
		{declared, strings.Replace(strip, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(strip, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(strip, `"column":"body",`, "", 1), "column required_field"},
		{lua, strings.Replace(strip, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(strip, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(strip, `"body"`, "120", 1), "column invalid_schema"},
		{lua, strings.Replace(strip, "result", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(strip, "output_column", "extra", 1), "extra unknown_field"},
		// № 037 @D11.15.5.
		{declared, reverse, ""},
		{lua, strings.Replace(reverse, `,"output_column":"reversed"`, "", 1), ""},
		{declared, strings.Replace(reverse, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(reverse, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(reverse, `"column":"body",`, "", 1), "column required_field"},
		{lua, strings.Replace(reverse, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(reverse, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(reverse, `"body"`, "120", 1), "column invalid_schema"},
		{lua, strings.Replace(reverse, "reversed", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(reverse, "output_column", "extra", 1), "extra unknown_field"},
		// № 037 @D11.15.4.
		{declared, padding, ""},
		{lua, padding, ""},
		{declared, strings.Replace(padding, `archived`, `orders`, 1), "table unknown_table"},
		{lua, strings.Replace(padding, `"table":"archived",`, ``, 1), "table required_field"},
		{lua, strings.Replace(padding, `"column":"body",`, ``, 1), "column required_field"},
		{lua, strings.Replace(padding, `archived`, `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(padding, `body`, ` `, 1), "column invalid_schema"},
		{lua, strings.Replace(padding, `padded`, ` `, 1), "output_column invalid_schema"},
		{lua, strings.Replace(padding, `padded`, `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(padding, `"length":4,`, ``, 1), "length required_field"},
		{lua, strings.Replace(padding, `4`, `1024`, 1), ""},
		{lua, strings.Replace(padding, `4`, `0`, 1), "length invalid_schema"},
		{lua, strings.Replace(padding, `4`, `1.5`, 1), "length invalid_schema"},
		{lua, strings.Replace(padding, `4`, `1025`, 1), "length invalid_schema"},
		{lua, strings.Replace(padding, `4`, `"4"`, 1), "length invalid_schema"},
		{lua, strings.Replace(padding, `right`, `private-marker`, 1), "side invalid_schema"},
		{lua, strings.Replace(padding, `right`, ``, 1), "side invalid_schema"},
		{lua, strings.Replace(padding, ` `, ``, 1), ""},
		{lua, strings.Replace(padding, ` `, `x\u0000`, 1), "fill invalid_schema"},
		{lua, strings.Replace(padding, `" "`, `0`, 1), "fill invalid_schema"},
		{lua, strings.Replace(padding, `fill`, `extra`, 1), "extra unknown_field"},
		{lua, strings.Replace(padding, " ", strings.Repeat("🌐", 1024), 1), ""},
		{lua, strings.Replace(padding, " ", strings.Repeat("🌐", 1025), 1), "fill invalid_schema"},
		// № 037 @D11.15.3.
		{declared, base64, ""},
		{lua, strings.Replace(base64, `,"mode":"decode","output_column":"original"`, "", 1), ""},
		{declared, strings.Replace(base64, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(base64, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(base64, `"column":"body",`, "", 1), "column required_field"},
		{lua, strings.Replace(base64, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(base64, "body", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(base64, "original", "", 1), "output_column invalid_schema"},
		{lua, strings.Replace(base64, "original", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(base64, "decode", "", 1), "mode invalid_schema"},
		{lua, strings.Replace(base64, "decode", "private-marker", 1), "mode invalid_schema"},
		{lua, strings.Replace(base64, "mode", "extra", 1), "extra unknown_field"},
		// № 037 @D11.15.2.
		{declared, similar, ""},
		{lua, strings.Replace(similar, `,"algorithm":"jaccard","output_column":"score"`, "", 1), ""},
		{declared, strings.Replace(similar, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(similar, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(similar, `"left_column":"lhs",`, "", 1), "left_column required_field"},
		{lua, strings.Replace(similar, `"right_column":"rhs",`, "", 1), "right_column required_field"},
		{lua, strings.Replace(similar, "archived", " ", 1), "table invalid_schema"},
		{lua, strings.Replace(similar, "lhs", `x\u0000`, 1), "left_column invalid_schema"},
		{lua, strings.Replace(similar, "rhs", " ", 1), "right_column invalid_schema"},
		{lua, strings.Replace(similar, "score", "", 1), "output_column invalid_schema"},
		{lua, strings.Replace(similar, "score", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(similar, "jaccard", "", 1), "algorithm invalid_schema"},
		{lua, strings.Replace(similar, "jaccard", "private-marker", 1), "algorithm invalid_schema"},
		{lua, strings.Replace(similar, "algorithm", "column", 1), "column unknown_field"},
		// № 037 @D11.15.1.
		{declared, urlNode, ""},
		{lua, strings.Replace(urlNode, `,"kind":"path","output_column":"page"`, "", 1), ""},
		{declared, strings.Replace(urlNode, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(urlNode, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(urlNode, `"column":"url",`, "", 1), "column required_field"},
		{lua, strings.Replace(urlNode, "archived", `x\u0000`, 1), "table invalid_schema"},
		{lua, strings.Replace(urlNode, `"url"`, `" "`, 1), "column invalid_schema"},
		{lua, strings.Replace(urlNode, "page", "", 1), "output_column invalid_schema"},
		{lua, strings.Replace(urlNode, "page", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(urlNode, "path", "", 1), "kind invalid_schema"},
		{lua, strings.Replace(urlNode, "path", "private-marker", 1), "kind invalid_schema"},
		{lua, strings.Replace(urlNode, "kind", "extra", 1), "extra unknown_field"},
		// № 037 @D11.13.4.
		{lua, hashNode, ""},
		{declared, hashNode, ""},
		{declared, strings.Replace(hashNode, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(hashNode, "tags", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(hashNode, "digest", `x\u0000`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(hashNode, "sha256", "", 1), "algorithm invalid_schema"},
		{lua, strings.Replace(hashNode, "sha256", "sha512", 1), "algorithm invalid_schema"},
		// № 037 @D11.13.2.
		{lua, concat, ""},
		{declared, sub, ""},
		{declared, strings.Replace(sub, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(concat, "tags", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(concat, `" "`, `"x\u0000"`, 1), "suffix invalid_schema"},
		{lua, strings.Replace(concat, "xf.concat", "xf.trim", 1), "suffix unknown_field"},
		{lua, strings.Replace(sub, `"start":2`, `"start":0`, 1), "start invalid_schema"},
		{lua, strings.Replace(sub, "-1", "0", 1), ""},
		{lua, strings.Replace(sub, "-1", "0.1", 1), "length invalid_schema"},
		{lua, strings.Replace(sub, "-1", "-2147483648", 1), "length invalid_schema"},
		{lua, strings.NewReplacer("xf.concat", "xf.case", "suffix", "mode").Replace(concat), "mode invalid_schema"},
		{lua, strings.NewReplacer("xf.concat", "xf.length", "suffix", "unit").Replace(concat), "unit invalid_schema"},
		// № 037 @D11.13.1.
		{lua, split, ""},
		{declared, split, ""},
		{declared, strings.Replace(split, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(split, "tags", " ", 1), "column invalid_schema"},
		{lua, strings.Replace(split, "parts", " ", 1), "output_column invalid_schema"},
		{lua, strings.Replace(split, `" "`, `"x\u0000"`, 1), "separator invalid_schema"},
		// № 037 @D11.12.2.
		{lua, sessions, ""},
		{declared, sessions, ""},
		{declared, strings.Replace(sessions, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(sessions, "0.5", "0", 1), "gap invalid_schema"},
		{lua, strings.Replace(sessions, "hours", "days", 1), "gap_unit invalid_schema"},
		{lua, strings.Replace(sessions, `"client"`, `"client","client"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(sessions, "client", " ", 1), "group_by/0 invalid_schema"},
		{lua, strings.Replace(sessions, `"ts"`, `"x\u0000"`, 1), "time_column invalid_schema"},
		{lua, strings.Replace(sessions, `"hours"`, `"hours","seq_column":" "`, 1), "seq_column invalid_schema"},
		// № 037 @D11.12.1.
		{lua, lag, ""},
		{declared, lag, ""},
		{declared, strings.Replace(lag, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(lag, "prev", " ", 1), "output_column invalid_schema"},
		{lua, strings.Replace(lag, `"offset":0`, `"offset":0.5`, 1), "offset invalid_schema"},
		{lua, strings.Replace(lag, `"region"`, `"region","region"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(lag, `{"column":"day"}`, "", 1), "order_by invalid_schema"},
		{lua, strings.Replace(lag, "xf.lag", "xf.last", 1), "offset unknown_field"},
		// № 037 @D11.10.3.
		{lua, strings.Replace(quantile, "0.95", "0", 1), ""},
		{declared, strings.Replace(quantile, "0.95", "1", 1), ""},
		{declared, strings.Replace(quantile, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(quantile, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(quantile, `"column":"amount",`, "", 1), "column required_field"},
		{lua, strings.Replace(quantile, `"quantile":0.95,`, "", 1), "quantile required_field"},
		{lua, strings.Replace(quantile, "0.95", "-0.1", 1), "quantile invalid_schema"},
		{lua, strings.Replace(quantile, "0.95", "95", 1), "quantile invalid_schema"},
		{lua, strings.Replace(quantile, "0.95", `"0.95"`, 1), "quantile invalid_schema"},
		{lua, strings.Replace(quantile, `"region"`, `"region","region"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(quantile, `"output_column":"p95",`, "", 1), "output_column required_field"},
		{lua, strings.Replace(quantile, "p95", "  ", 1), "output_column invalid_schema"},
		{lua, strings.Replace(quantile, "p95", `x\u0000y`, 1), "output_column invalid_schema"},
		{lua, strings.Replace(quantile, `"group_by"`, `"sql":"x","group_by"`, 1), "sql unknown_field"},
		// № 037 @D11.10.2.
		{lua, aggwin, ""},
		{declared, running, ""},
		{declared, strings.Replace(aggwin, "archived", "orders", 1), "table unknown_table"},
		{check, running, "table unknown_table"},
		{lua, cumulative, "order_by required_field"},
		{lua, strings.Replace(running, `{"column":"day"}`, "", 1), "order_by invalid_schema"},
		{lua, strings.Replace(running, `"day"`, `"day","nulls":"end"`, 1), "order_by/0/nulls invalid_schema"},
		{lua, strings.Replace(aggwin, `"region"`, `"region","region"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(aggwin, `"column":"amount",`, "", 1), "column required_field"},
		{lua, strings.Replace(aggwin, `"func":"sum",`, "", 1), "func required_field"},
		{lua, strings.Replace(aggwin, "sum", "sql", 1), "func invalid_schema"},
		{lua, strings.Replace(aggwin, `"output_column":"total",`, "", 1), "output_column required_field"},
		{lua, strings.Replace(aggwin, "total", "", 1), "output_column invalid_schema"},
		{lua, strings.Replace(aggwin, "total", "  ", 1), "output_column invalid_schema"},
		{lua, strings.Replace(running, "total", `x\u0000y`, 1), "output_column invalid_schema"},
		// № 037 @D11.10.1.
		{lua, rollup, ""},
		{declared, cube, ""},
		{declared, strings.Replace(rollup, "archived", "orders", 1), "table unknown_table"},
		{check, cube, "table unknown_table"},
		{lua, strings.Replace(rollup, `"group_by":["region"],`, "", 1), "group_by required_field"},
		{lua, strings.Replace(cube, `"region"`, "", 1), "group_by invalid_schema"},
		{lua, strings.Replace(rollup, `"region"`, `"a","b","c","d","e","f","g"`, 1), "group_by invalid_schema"},
		{lua, strings.Replace(cube, `"region"`, `"region","region"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(rollup, metrics, "", 1), "aggregations invalid_schema"},
		{lua, strings.Replace(cube, `,"column":"amount"`, "", 1), "aggregations/1/column required_field"},
		// № 037 @D11.09.3.
		{lua, forward, ""},
		{declared, strings.Replace(forward, "forward", "backward", 1), ""},
		{declared, constant, ""},
		{declared, strings.Replace(forward, "archived", "orders", 1), "table unknown_table"},
		{check, constant, "table unknown_table"},
		{lua, strings.Replace(forward, `"column":"v",`, "", 1), "column required_field"},
		{lua, strings.Replace(forward, `,"order_by":[{"column":"t"}]`, "", 1), "order_by required_field"},
		{lua, strings.Replace(forward, `{"column":"t"}`, "", 1), "order_by invalid_schema"},
		{lua, strings.Replace(forward, `"sensor"`, `"sensor","sensor"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(constant, `,"value":""`, "", 1), "value required_field"},
		{lua, strings.Replace(constant, `""`, "0", 1), "value invalid_schema"},
		// № 037 @D11.09.2.
		{lua, rank, ""},
		{declared, strings.Replace(rank, `"group_by":["region"],`, "", 1), ""},
		{declared, strings.Replace(rank, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(rank, `"count":2e0,`, "", 1), "count required_field"},
		{lua, strings.Replace(rank, "2e0", "0", 1), "count invalid_schema"},
		{lua, strings.Replace(rank, `"region"`, `"region","region"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(rank, `,"order_by":[{"column":"amount"}]`, "", 1), "order_by required_field"},
		{lua, strings.Replace(rank, `{"column":"amount"}`, "", 1), "order_by invalid_schema"},
		{lua, strings.Replace(rank, `"amount"`, `"amount","direction":"up"`, 1), "order_by/0/direction invalid_schema"},
		{lua, strings.Replace(rank, `"amount"`, `"amount","nulls":"end"`, 1), "order_by/0/nulls invalid_schema"},
		{lua, strings.Replace(rank, `"amount"`, `"amount","sql":"x"`, 1), "order_by/0/sql unknown_field"},
		// № 037 @D11.09.1.
		{lua, sample, ""},
		{declared, strings.Replace(sample, `,"seed":2e0`, "", 1), ""},
		{declared, strings.Replace(sample, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(sample, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(sample, `,"count":2.0`, "", 1), "count required_field"},
		{lua, strings.Replace(sample, "2.0", "-1", 1), "count invalid_schema"},
		{lua, strings.Replace(sample, "2e0", "0.5", 1), "seed invalid_schema"},
		{lua, strings.Replace(sample, "seed", "percent", 1), "percent unknown_field"},
		{lua, strings.Replace(sample, `"seed":2e0`, `"order_by":[]`, 1), "order_by unknown_field"},
		// № 037 @D11.08.2.
		{lua, key, ""},
		{declared, strings.Replace(key, `"fields"`, `"mode":"sequence","fields"`, 1), ""},
		{declared, strings.Replace(key, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(key, `"fields"`, `"mode":"uuid","fields"`, 1), "mode invalid_schema"},
		{lua, strings.Replace(key, `"id","day"`, "", 1), "fields invalid_schema"},
		{lua, strings.Replace(key, "day", "id", 1), "fields/1 duplicate_reference"},
		{lua, strings.Replace(key, "day", "  ", 1), "fields/1 invalid_schema"},
		{lua, strings.Replace(key, "day", `x\u0000y`, 1), "fields/1 invalid_schema"},
		{lua, strings.Replace(key, "sk", "  ", 1), "column invalid_schema"},
		// № 037 @D11.08.1.
		{lua, uuid, ""},
		{declared, uuid, ""},
		{declared, strings.Replace(uuid, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(uuid, `"table":"archived",`, "", 1), "table required_field"},
		{lua, strings.Replace(uuid, `,"column":"event_id"`, "", 1), "column required_field"},
		{lua, strings.Replace(uuid, "event_id", "", 1), "column invalid_schema"},
		{lua, strings.Replace(uuid, "event_id", "  ", 1), "column invalid_schema"},
		{lua, strings.Replace(uuid, "event_id", `x\u0000y`, 1), "column invalid_schema"},
		{lua, strings.Replace(uuid, `"column"`, `"target_type":"string","column"`, 1), "target_type unknown_field"},
		// № 037 @D11.04.
		{lua, count, ""},
		{declared, group, ""},
		{check, count, "table unknown_table"},
		{declared, strings.Replace(group, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(count, "archived", "", 1), "table invalid_schema"},
		{lua, strings.Replace(group, "region", "", 1), "group_by/0 invalid_schema"},
		{lua, strings.Replace(group, `"region"`, `"region","region"`, 1), "group_by/1 duplicate_reference"},
		{lua, strings.Replace(count, "xf.count", "xf.groupby", 1), "aggregations required_field"},
		{lua, strings.Replace(group, metrics, "", 1), "aggregations invalid_schema"},
		{lua, strings.Replace(count, `"table"`, `"aggregations":[],"table"`, 1), "aggregations unknown_field"},
		{lua, strings.Replace(group, "sum", "sql", 1), "aggregations/1/func invalid_schema"},
		{lua, strings.Replace(group, `,"column":"amount"`, "", 1), "aggregations/1/column required_field"},
		{lua, strings.Replace(group, `"rows"`, `"rows","column":""`, 1), "aggregations/0/column invalid_schema"},
		{lua, strings.Replace(group, `,"output":"total"`, "", 1), "aggregations/1/output required_field"},
		{lua, strings.Replace(group, `"rows"`, `"rows","sql":""`, 1), "aggregations/0/sql unknown_field"},
		// № 037 @D11.03.3.
		{lua, ordered, ""},
		{declared, first, ""},
		{lua, skip, ""},
		{check, ordered, "table unknown_table"},
		{check, first, "table unknown_table"},
		{declared, strings.Replace(skip, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(ordered, `[{"column":"id","direction":"asc","nulls":"last"}]`, "[]", 1), "order_by invalid_schema"},
		{lua, strings.Replace(ordered, `"column":"id"`, `"column":""`, 1), "order_by/0/column invalid_schema"},
		{lua, strings.Replace(ordered, "asc", "up", 1), "order_by/0/direction invalid_schema"},
		{lua, strings.Replace(ordered, "last", "end", 1), "order_by/0/nulls invalid_schema"},
		{lua, strings.Replace(ordered, "nulls", "sql", 1), "order_by/0/sql unknown_field"},
		{lua, strings.Replace(first, `,"count":10`, "", 1), "count required_field"},
		{lua, strings.Replace(first, "10", "0.5", 1), "count invalid_schema"},
		{lua, strings.Replace(first, "10", "-1", 1), "count invalid_schema"},
		{lua, strings.Replace(first, "10", "2147483648", 1), "count invalid_schema"},
		// № 037 @D11.03.2.
		{lua, distinct, ""},
		{declared, distinct, ""},
		{check, distinct, "table unknown_table"},
		{declared, strings.Replace(distinct, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(distinct, `"columns":["client"],`, "", 1), "order_by invalid_schema"},
		{lua, strings.Replace(distinct, `"client"`, "", 1), "order_by invalid_schema"},
		{lua, strings.Replace(distinct, `"client"`, `""`, 1), "columns/0 invalid_schema"},
		{lua, strings.Replace(distinct, `"amount"`, `"amount","amount"`, 1), "order_by/1 duplicate_reference"},
		// № 037 @D11.03.1.
		{lua, filter, ""},
		{declared, filter, ""},
		{check, filter, "table unknown_table"},
		{declared, strings.Replace(filter, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(filter, "between", "sql", 1), "conditions/1/op invalid_schema"},
		{lua, strings.Replace(filter, `,"2"`, "", 1), "conditions/1/values invalid_schema"},
		{lua, strings.Replace(filter, `,"values":["1","2"]`, "", 1), "conditions/1/values required_field"},
		{lua, strings.Replace(filter, `"2"`, "2", 1), "conditions/1/values/1 invalid_schema"},
		{lua, strings.Replace(filter, "qty", "", 1), "conditions/1/column invalid_schema"},
		{lua, strings.Replace(filter, `"op"`, `"sql":"select 1","op"`, 1), "conditions/0/sql unknown_field"},
		{lua, strings.Replace(filter, "any", "none", 1), "match invalid_schema"},
		{lua, strings.Replace(filter, "reject", "none", 1), "mode invalid_schema"},
		// № 037 @D11.02.3.
		{lua, compare, ""},
		{declared, compare, ""},
		{declared, strings.Replace(compare, "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(compare, "gt", "sql", 1), "op invalid_schema"},
		{lua, strings.Replace(compare, "limit", "", 1), "right invalid_schema"},
		{lua, strings.Replace(compare, `"left"`, `"target_type":"bool","left"`, 1), "target_type unknown_field"},
		{lua, add(deep), ""},
		{declared, add(wide), ""},
		{lua, fill(strings.Repeat(field+",", 31) + value), ""},
		{declared, fill(field + "," + value), ""},
		{check, add(field), "table unknown_table"},
		{declared, strings.Replace(fill(field), "archived", "orders", 1), "table unknown_table"},
		{lua, strings.Replace(add(field), "decimal", "string", 1), "rounding invalid_schema"},
		{lua, add(plus(deep, field)), "expression" + strings.Repeat("/left", 8) + " invalid_schema"},
		{declared, add(plus(wide, field)), "expression invalid_schema"},
		{lua, add(plus(value, `{"op":"add","left":`+field+`}`)), "expression/right/right required_field"},
		{lua, add(plus(strings.Replace(plus(field, value), "add", "sql", 1), field)), "expression/left/op invalid_schema"},
		{lua, add(plus(field, `{"column":"id","x/y":1}`)), "expression/right/x~1y unknown_field"},
		{lua, add(`"select 1"`), "expression invalid_schema"},
		{lua, add(plus(field, "{}")), "expression/right invalid_schema"},
		{lua, fill(""), "values invalid_schema"},
		{lua, fill(strings.Repeat(field+",", 32) + value), "values invalid_schema"},
		{lua, fill(field + `,{"type":"string","value":1}`), "values/1/value invalid_schema"},
		{declared, fill(plus(field, value)), "values/0 invalid_schema"},
	} {
		raw := reportDocument(
			sourceNode,
			tc.input,
			tc.node,
			sinkNode("pick", "pick"),
		)
		_, full := dsl.Validate(raw, dsl.ValidationContext{})
		projected, _, _ := dsl.PreviewBranch(raw, "pick")
		_, branch := dsl.ValidateBranch(projected)

		for _, result := range []dsl.ValidationResult{full, branch} {
			if tc.want == "" {
				require.True(t, result.Valid, result.Fields)

				continue
			}

			require.Equal(
				t,
				[]string{"/nodes/2/properties/" + tc.want},
				fieldKeys(result.Fields),
			)
			require.NotContains(t, result.Fields[0].Message, "private-marker")
		}
	}
}

// № 037 @D11.05 @D11.11.
func TestJoinInputs(t *testing.T) {
	t.Parallel()

	const (
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"regions"},{"name":"codes"}]}}`
		lua      = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}"}}`
		check    = `{"id":"a","component":"qa.assert","inputs":["orders"],"properties":{"sql":"select 1"}}`
		pair     = `{"left":"customer","right":"id"}`
		node     = `{"id":"pick","component":"xf.join","inputs":["orders","a"],"properties":{"left_table":"orders","right_table":"regions","join_type":"inner","keys":[` + pair + `]}}`
		cross    = `{"id":"pick","component":"xf.join.cross","inputs":["a","orders"],"properties":{"left_table":"orders","right_table":"regions"}}`
	)

	for _, tc := range []struct{ input, old, replacement, want string }{
		{declared, node, cross, ""},
		{lua, node, cross, ""},
		{declared, node, strings.Replace(cross, "regions", "missing", 1), "properties/right_table unknown_table"},
		{declared, node, strings.Replace(cross, "regions", "orders", 1), "properties/right_table duplicate_reference"},
		{declared, node, strings.Replace(cross, `"a","orders"`, `"a"`, 1), "inputs input_count"},
		{declared, node, strings.Replace(cross, `"regions"`, `"regions","join_type":"inner"`, 1), "properties/join_type unknown_field"},
		{declared, `["orders","a"]`, `["a","orders"]`, ""},
		{lua, pair, pair + `,{"left":"date","right":"day"}`, ""},
		{declared, `["orders","a"]`, `["a"]`, "inputs input_count"},
		{declared, "regions", "missing", "properties/right_table unknown_table"},
		{declared, `"left_table":"orders"`, `"left_table":"missing"`, "properties/left_table unknown_table"},
		{check, "", "", "properties/right_table unknown_table"},
		{declared, `"left_table":"orders"`, `"left_table":"codes"`, "properties/right_table duplicate_reference"},
		{lua, "regions", "orders", "properties/right_table duplicate_reference"},
		{lua, `"left_table":"orders"`, `"left_table":"codes"`, "properties/right_table duplicate_reference"},
		{lua, "inner", "cross", "properties/join_type invalid_schema"},
		{lua, "xf.join", "xf.lookup", "properties/join_type unknown_field"},
		{lua, pair, "", "properties/keys invalid_schema"},
		{lua, `,"right":"id"`, "", "properties/keys/0/right required_field"},
		{lua, pair, pair + `,{"left":"customer","right":"day"}`, "properties/keys/1/left duplicate_reference"},
		{declared, pair, pair + `,{"left":"date","right":"id"}`, "properties/keys/1/right duplicate_reference"},
	} {
		pick := strings.Replace(node, tc.old, tc.replacement, 1)
		raw := reportDocument(
			sourceNode,
			tc.input,
			pick,
			sinkNode("pick", "pick"),
		)
		_, full := dsl.Validate(raw, dsl.ValidationContext{})
		projected, _, _ := dsl.PreviewBranch(raw, "pick")
		_, branch := dsl.ValidateBranch(projected)

		for _, result := range []dsl.ValidationResult{full, branch} {
			if tc.want == "" {
				require.True(t, result.Valid, result.Fields)

				continue
			}

			require.Equal(
				t,
				[]string{"/nodes/2/" + tc.want},
				fieldKeys(result.Fields),
				pick,
			)
		}
	}

	second := strings.Replace(lua, `"id":"a"`, `"id":"b"`, 1)
	pick := strings.Replace(node, `["orders","a"]`, `["a","b"]`, 1)

	for _, input := range []string{lua, declared} {
		raw := reportDocument(
			sourceNode,
			input,
			second,
			pick,
			sinkNode("pick", "pick"),
		)
		_, result := dsl.Validate(raw, dsl.ValidationContext{})
		require.True(t, result.Valid, result.Fields)
	}
}

// № 037 @D11.06.
func TestSetOperationInputs(t *testing.T) {
	t.Parallel()

	const (
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"regions"},{"name":"codes"}]}}`
		lua      = `{"id":"b","component":"xf.lua","inputs":["a"],"properties":{"script":"return {}"}}`
		node     = `{"id":"pick","component":"xf.except","inputs":["b","orders","a"],"properties":{"tables":["codes","orders","other"],"match_by":"position"}}`
	)

	for _, tc := range []struct{ old, replacement, want string }{
		{"xf.except", "xf.union", ""},
		{"xf.except", "xf.unionall", ""},
		{"xf.except", "xf.intersect", ""},
		{`["b","orders","a"]`, `["orders","a","b"]`, ""},
		{`,"match_by":"position"`, "", ""},
		{`"orders","a"]`, `"a"]`, "properties/tables input_count"},
		{`["b","orders","a"]`, `["b"]`, "inputs input_count"},
		{`["b","orders","a"]`, `["b","a","orders","missing"]`, "inputs input_count"},
		{`["codes","orders","other"]`, `["codes"]`, "properties/tables invalid_schema"},
		{`"other"]`, `"other","fourth"]`, "properties/tables invalid_schema"},
		{`,"other"]`, `]`, "properties/tables input_count"},
		{"other", "codes", "properties/tables/2 duplicate_reference"},
		{"other", "regions", "properties/tables/2 duplicate_reference"},
		{"codes", "other2", "properties/tables/2 duplicate_reference"},
		{"position", "invalid", "properties/match_by invalid_schema"},
	} {
		pick := strings.Replace(node, tc.old, tc.replacement, 1)
		raw := reportDocument(
			sourceNode,
			declared,
			lua,
			pick,
			sinkNode("pick", "pick"),
		)
		_, full := dsl.Validate(raw, dsl.ValidationContext{})
		projected, _, _ := dsl.PreviewBranch(raw, "pick")
		_, branch := dsl.ValidateBranch(projected)

		for _, result := range []dsl.ValidationResult{full, branch} {
			if tc.want == "" {
				require.True(t, result.Valid, result.Fields)

				continue
			}

			require.Equal(
				t,
				[]string{"/nodes/3/" + tc.want},
				fieldKeys(result.Fields),
				pick,
			)
		}
	}

	pick := strings.Replace(node, `"b","orders"`, `"orders"`, 1)

	pick = strings.Replace(pick, `,"other"]`, `]`, 1)

	raw := reportDocument(sourceNode, declared, pick, sinkNode("pick", "pick"))
	_, result := dsl.Validate(raw, dsl.ValidationContext{})
	require.True(t, result.Valid, result.Fields)

	pick = strings.Replace(pick, "codes", "missing", 1)
	raw = reportDocument(sourceNode, declared, pick, sinkNode("pick", "pick"))
	_, result = dsl.Validate(raw, dsl.ValidationContext{})
	require.Equal(
		t,
		[]string{"/nodes/2/properties/tables/0 unknown_table"},
		fieldKeys(result.Fields),
	)
}

// № 037 @D11.07.
func TestMapInputs(t *testing.T) {
	t.Parallel()

	const (
		declared = `{"id":"a","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"regions"},{"name":"codes"}]}}`
		pair     = `{"left":"customer","right":"id"}`
		lookup   = `{"table":"regions","keys":[` + pair + `]}`
		fields   = `{"table":"orders","field":"id","name":"order_id"},{"table":"regions","field":"id","name":"region_id"}`
		node     = `{"id":"pick","component":"xf.map","inputs":["a","orders"],"properties":{"main_table":"orders","lookups":[` + lookup + `],"fields":[` + fields + `]}}`
	)

	for _, tc := range []struct{ old, replacement, want string }{
		{`["a","orders"]`, `["orders","a"]`, ""},
		{pair, pair + `,{"left":"date","right":"day"}`, ""},
		{`"keys":`, `"join_type":"inner","keys":`, ""},
		{`"keys":`, `"join_type":"left","keys":`, ""},
		{`"keys":`, `"join_type":"right","keys":`, "lookups/0/join_type invalid_schema"},
		{pair, "", "lookups/0/keys invalid_schema"},
		{`,"right":"id"`, "", "lookups/0/keys/0/right required_field"},
		{pair, pair + `,{"left":"customer","right":"day"}`, "lookups/0/keys/1/left duplicate_reference"},
		{pair, pair + `,{"left":"date","right":"id"}`, "lookups/0/keys/1/right duplicate_reference"},
		{`"main_table":"orders"`, `"main_table":"codes"`, "lookups/0/table duplicate_reference"},
		{"regions", "missing", "lookups/0/table unknown_table"},
		{lookup, "", "lookups input_count"},
		{fields, "", "fields invalid_schema"},
		{fields, "null", "fields/0 invalid_schema"},
		{`"table":"orders"`, `"table":"codes"`, "fields/0/table unknown_table"},
		{`"field":"id"`, `"field":""`, "fields/0/field invalid_schema"},
		{`,"name":"order_id"`, "", "fields/0/name required_field"},
		{"region_id", "ORDER_ID", "fields/1/name duplicate_reference"},
		{"order_id", "   ", "fields/0/name invalid_schema"},
		{"order_id", `x\u0000y`, "fields/0/name invalid_schema"},
		{`"field":"id"`, `"field":"\t"`, "fields/0/field invalid_schema"},
		{"customer", " ", "lookups/0/keys/0/left invalid_schema"},
		{`"field":"id"`, `"expression":"id","field":"id"`, "fields/0/expression unknown_field"},
	} {
		pick := strings.Replace(node, tc.old, tc.replacement, 1)
		raw := reportDocument(
			sourceNode,
			declared,
			pick,
			sinkNode("pick", "pick"),
		)
		_, full := dsl.Validate(raw, dsl.ValidationContext{})
		projected, _, _ := dsl.PreviewBranch(raw, "pick")
		_, branch := dsl.ValidateBranch(projected)

		for _, result := range []dsl.ValidationResult{full, branch} {
			if tc.want == "" {
				require.True(t, result.Valid, result.Fields)

				continue
			}

			require.Equal(
				t,
				[]string{"/nodes/2/properties/" + tc.want},
				fieldKeys(result.Fields),
				pick,
			)
		}
	}
}
