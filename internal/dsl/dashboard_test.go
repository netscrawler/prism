package dsl_test

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestDashboardLayout(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		`{"schema_version":2,"panels":[{"id":"a","responsive":{
            "desktop":{"order":0,"hidden":false},
            "tablet":{"layout":{"x":8,"y":999,"w":4,"h":100}},
            "phone":{"order":999,"hidden":true}}}],"items":[{"panel":"a"}]}`,
		`{"schema_version":2,"panels":[{"id":"a"}],"items":[{"panel":"a"}]}`,
		`{"schema_version":2,"panels":[{"id":"a","layout":{"x":8,"y":999,"w":4,"h":100}},{"id":"b"}],"items":[{"panel":"a"},{"panel":"b"}]}`,
		`{"schema_version":2,"panels":[{"id":"a"},{"id":"b"},{"id":"c"},{"id":"d"},{"id":"e"},{"id":"f"}],
  "items":[{"panel":"a"},{"group":{"id":"g","collapsed":true,"panels":["c","b"]}},{"panel":"d"}],
  "tabs":[{"id":"first","items":[{"group":{"id":"h","collapsed":false,"panels":["e"]}},{"panel":"f"}]},{"id":"last"}]}`,
	} {
		d, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		require.True(t, result.Valid, "%+v", result.Fields)

		encoded, err := json.Marshal(d)
		require.NoError(t, err)
		require.JSONEq(t, raw, string(encoded))
	}
}

func TestDashboardInvalidResponsive(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ raw, path string }{
		{`{"watch":{}}`, "watch"},
		{`{"desktop":{"order":-1}}`, "desktop/order"},
		{`{"desktop":{"order":1000}}`, "desktop/order"},
		{`{"tablet":{"order":1.5}}`, "tablet/order"},
		{`{"tablet":{"hidden":1}}`, "tablet/hidden"},
		{`{"phone":{"layout":{"x":10,"y":0,"w":3,"h":1}}}`, "phone/layout/w"},
	} {
		raw := `{"schema_version":2,"panels":[{"id":"a","responsive":` + tc.raw + `}],"items":[{"panel":"a"}]}`
		_, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		require.NotEmpty(t, result.Fields, tc.raw)
		require.Equal(t, "/panels/0/responsive/"+tc.path, result.Fields[0].Path)
	}
}

func TestDashboardInvalidGeometry(t *testing.T) {
	t.Parallel()

	for _, layout := range []string{
		`{"x":0,"y":0,"w":12}`,
		`{"x":-1,"y":0,"w":1,"h":1}`,
		`{"x":0,"y":-1,"w":1,"h":1}`,
		`{"x":0,"y":1000,"w":1,"h":1}`,
		`{"x":0,"y":0,"w":0,"h":1}`,
		`{"x":8,"y":0,"w":5,"h":1}`,
		`{"x":0,"y":0,"w":12,"h":0}`,
		`{"x":0,"y":0,"w":12,"h":101}`,
		`{"x":0,"y":0,"w":12,"h":1.5}`,
	} {
		raw := `{"schema_version":2,"panels":[{"id":"a","layout":` + layout + `}],"items":[{"panel":"a"}]}`
		_, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		require.NotEmpty(t, result.Fields, layout)
		require.True(
			t,
			strings.HasPrefix(result.Fields[0].Path, "/panels/0/layout"),
			"%+v",
			result.Fields,
		)
	}
}

func TestDashboardInvalidLayout(t *testing.T) {
	t.Parallel()

	const start = `{"schema_version":2,"panels":[{"id":"a"}],`

	for _, tc := range []struct{ raw, want string }{
		{`{"schema_version":1,"panels":[]}`, "/schema_version invalid_schema_version"},
		{start + `"extra":1}`, "/extra unknown_field"},
		{start + `"tabs":false}`, "/tabs invalid_type"},
		{start + `"items":[{}]}`, "/items/0 invalid_schema"},
		{start + `"items":[{"panel":"a","group":{"id":"g","panels":[]}}]}`, "/items/0 invalid_schema"},
		{start + `"items":[{"panel":"x"}]}`, "/items/0/panel unknown_panel"},
		{start + `"items":[]}`, "/panels/0/id unplaced_panel"},
		{start + `"items":[{"panel":"a"}],"tabs":[{"id":"t","items":[{"group":{"id":"g","panels":["a"]}}]}]}`, "/tabs/0/items/0/group/panels/0 duplicate_reference"},
		{`{"schema_version":2,"panels":[{"id":"a"},{"id":"a"}]}`, "/panels/1/id duplicate_id"},
		{`{"schema_version":2,"panels":[{"id":""}]}`, "/panels/0/id invalid_schema"},
		{start + `"tabs":[{"id":"bad-id"}]}`, "/tabs/0/id invalid_schema"},
		{start + `"items":[{"group":{"id":"` + strings.Repeat("x", 65) + `","panels":["a"]}}]}`, "/items/0/group/id invalid_schema"},
		{start + `"tabs":[{"id":"t"},{"id":"t"}]}`, "/tabs/1/id duplicate_id"},
		{start + `"tabs":[{"id":"t","items":[{"group":{"id":"g","panels":["a"]}}]},{"id":"u","items":[{"group":{"id":"g","panels":[]}}]}]}`, "/tabs/1/items/0/group/id duplicate_id"},
	} {
		d, result := dsl.ValidateDashboard(
			[]byte(tc.raw),
			dsl.ValidationContext{},
		)
		require.Contains(t, fieldKeys(result.Fields), tc.want)
		require.Zero(t, d)
	}
}

func TestDashboardGraphs(t *testing.T) {
	t.Parallel()

	const (
		shared = `"source":{"scope":"shared","node":"orders","table":"orders"}`
		local  = `"nodes":[` + sourceNode + `],"source":{"scope":"local","node":"orders","table":"orders"}`
		raw    = `{"schema_version":2,"nodes":[` + sourceNode + `],"panels":[{"id":"a",` + shared + `},{"id":"b",` + shared + `},{"id":"c",` + local + `},{"id":"d",` + local + `}],"items":[{"panel":"a"},{"panel":"b"},{"panel":"c"},{"panel":"d"}]}`
	)

	d, result := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
	require.True(t, result.Valid, "%+v", result.Fields)
	require.Len(t, d.Panels, 4)
	require.Equal(t, "local", d.Panels[2].Source.Scope)

	const cycle = `{"id":"x","component":"xf.sql","inputs":["x"],"properties":{"sql":"select 1"}}`

	expr := `{"column":"id"}`

	for range 9 {
		expr = `{"op":"add","left":` + expr + `,"right":{"column":"id"}}`
	}

	for _, tc := range []struct{ before, after, want string }{
		{shared, strings.Replace(shared, "shared", "local", 1), "/panels/0/source/node unknown_output_node"},
		{shared, strings.Replace(shared, `"table":"orders"`, `"table":"missing"`, 1), "/panels/0/source/table unknown_output_table"},
		{sourceNode, sourceNode + "," + sourceNode, "/nodes/1/id duplicate_node_id"},
		{local, `"nodes":[` + cycle + `]`, "/panels/2/nodes/0/inputs cycle"},
		{local, `"nodes":[` + strings.Replace(cycle, `["x"]`, `["orders"]`, 1) + `]`, "/panels/2/nodes/0/inputs/0 unknown_input"},
		{local, strings.Replace(local, "query", "typo", 1), "/panels/2/nodes/0/properties/typo unknown_field"},
		{local, `"nodes":[` + sourceNode + "," + sinkNode("orders", "orders") + `]`, "/panels/2/nodes/1/component invalid_dashboard_component"},
		{local, `"nodes":[{"id":"x","component":"xf.addcol","properties":{"expression":` + expr + `}}]`, "/panels/2/nodes/0/properties/expression" + strings.Repeat("/left", 8) + " invalid_schema"},
	} {
		invalid, res := dsl.ValidateDashboard(
			[]byte(strings.Replace(raw, tc.before, tc.after, 1)),
			dsl.ValidationContext{},
		)
		require.Contains(t, fieldKeys(res.Fields), tc.want)
		require.Zero(t, invalid)
	}
}

func TestDashboardVisualization(t *testing.T) {
	t.Parallel()

	const (
		start  = `{"schema_version":2,"nodes":[` + sourceNode + `],"panels":[{"id":"a",`
		source = `"source":{"scope":"shared","node":"orders","table":"orders"},`
		view   = `"visualization":`
		end    = `}],"items":[{"panel":"a"}]}`
	)

	for _, v := range []string{
		`{"kind":"table"}`,
		`{"kind":"line","x":"city","y":"total"}`,
		`{"kind":"pie","x":"city","y":"total"}`,
		`{"kind":"doughnut","x":"city","y":"total"}`,
		`{"kind":"scatter","x":"a","y":"b"}`,
		`{"kind":"bubble","x":"a","y":"b","size":"c"}`,
		`{"kind":"heatmap","x":"a","y":"b","value":"c"}`,
		`{"kind":"histogram","y":"a","bins":1}`,
		`{"kind":"histogram","y":"a","bins":100}`,
		`{"kind":"boxplot","x":"a","y":"b"}`,
		`{"kind":"treemap","x":"a","y":"b","value":"c"}`,
		`{"kind":"sankey","x":"a","y":"b","value":"c"}`,
		`{"kind":"waterfall","x":"a","y":"b"}`,
		`{"kind":"map","x":"a","y":"b","value":"c"}`,
		`{"kind":"geo_points","x":"a","y":"b","value":"c"}`,
		`{"kind":"geo_regions","x":"a","value":"c"}`,
		`{"kind":"logs","x":"a","y":"b","value":"c"}`,
		`{"kind":"json","value":"c"}`,
		`{"kind":"events","x":"a","value":"c"}`,
		`{"kind":"service_status","x":"a","value":"c"}`,
		`{"kind":"timeline","x":"a","y":"b","value":"c"}`,
		`{"kind":"gantt","x":"a","y":"b","value":"c"}`,
		`{"kind":"calendar","x":"a","y":"b","value":"c"}`,
		`{"kind":"state_history","x":"a","y":"b","value":"c","state":"d"}`,
		`{"kind":"pivot","x":"a","y":"b","value":"c"}`,
		`{"kind":"conditional_table","y":"a","warning":0}`,
		`{"kind":"conditional_table","y":"a","critical":-1}`,
		`{"kind":"conditional_table","y":"a","warning":-1,"critical":0}`,
		`{"kind":"bar","x":"city","series":[{"field":"total"},{"field":"count"}]}`,
		`{"kind":"area","x":"city","series":[{"field":"total"}]}`,
		`{"kind":"combo","x":"city","series":[{"field":"total","as":"bar"},{"field":"count","as":"line"}]}`,
		`{"kind":"stat","y":"total","warning":0,"critical":1}`,
		`{"kind":"kpi","y":"total","critical":0}`,
		`{"kind":"sparkline","y":"total","warning":-1.5}`,
		`{"kind":"gauge","y":"total","min":-5,"max":0}`,
		`{"kind":"bar_gauge","y":"total"}`,
	} {
		raw := start + source + view + v + end
		doc, res := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		require.True(t, res.Valid, "%+v", res.Fields)

		panel, res := dsl.ValidateLibraryPanel([]byte(`{` + view + v + `}`))
		require.True(t, res.Valid, "%+v", res.Fields)
		require.Equal(t, doc.Panels[0].Visualization, panel.Visualization)

		encoded, err := json.Marshal(doc)
		require.NoError(t, err)
		require.JSONEq(t, raw, string(encoded))
	}

	for _, tc := range []struct{ panel, path string }{
		{view + `{"kind":"table"}`, "/source required_field"},
		{source + view + `{"kind":"unknown"}`, "/visualization/kind invalid_schema"},
		{source + view + `{"kind":"line","x":"city"}`, "/visualization/y required_field"},
		{source + view + `{"kind":"line","x":"","y":"total"}`, "/visualization/x invalid_schema"},
		{source + view + `{"kind":"table","x":"city"}`, "/visualization invalid_schema"},
	} {
		_, res := dsl.ValidateDashboard(
			[]byte(start+tc.panel+end),
			dsl.ValidationContext{},
		)
		require.Contains(t, fieldKeys(res.Fields), "/panels/0"+tc.path)
	}

	for _, tc := range []struct{ settings, path string }{
		{`{"kind":"bar","x":"city"}`, "/series required_field"},
		{`{"kind":"area","x":"city","series":[]}`, "/series invalid_schema"},
		{
			`{"kind":"bar","x":"city","series":[` + strings.Repeat(`{"field":"v"},`, 20) + `{"field":"v"}]}`,
			"/series invalid_schema",
		},
		{`{"kind":"area","x":"city","series":[{"field":"x","as":"line"}]}`, "/series/0/as unknown_field"},
		{`{"kind":"combo","x":"city","series":[{"field":"v"}]}`, "/series/0/as required_field"},
		{`{"kind":"combo","x":"city","series":[{"field":"v","as":"area"}]}`, "/series/0/as invalid_schema"},
		{`{"kind":"pie","x":"city"}`, "/y required_field"},
		{`{"kind":"doughnut","x":"city","y":"amount","warning":0}`, " invalid_schema"},
		{`{"kind":"scatter","x":"a","y":"b","size":"c"}`, " invalid_schema"},
		{`{"kind":"bubble","x":"a","y":"b"}`, "/size required_field"},
		{`{"kind":"heatmap","x":"a","y":"b","value":""}`, "/value invalid_schema"},
		{`{"kind":"histogram","y":"a"}`, "/bins required_field"},
		{`{"kind":"histogram","y":"a","bins":0}`, "/bins invalid_schema"},
		{`{"kind":"histogram","y":"a","bins":101}`, "/bins invalid_schema"},
		{`{"kind":"histogram","y":"a","bins":1.5}`, "/bins invalid_type"},
		{`{"kind":"boxplot","y":"a"}`, "/x required_field"},
		{`{"kind":"treemap","x":"a","y":"b"}`, "/value required_field"},
		{`{"kind":"sankey","x":"a","value":"b"}`, "/y required_field"},
		{`{"kind":"waterfall","x":"a","y":"b","value":"c"}`, " invalid_schema"},
		{`{"kind":"map","y":"b","value":"c"}`, "/x required_field"},
		{`{"kind":"geo_points","x":"a","value":"c"}`, "/y required_field"},
		{`{"kind":"geo_regions","x":"a"}`, "/value required_field"},
		{`{"kind":"geo_regions","x":"a","y":"b","value":"c"}`, " invalid_schema"},
		{`{"kind":"logs","x":"a","value":"c"}`, "/y required_field"},
		{`{"kind":"logs","x":"a","y":"b","value":"c","bins":1}`, " invalid_schema"},
		{`{"kind":"json"}`, "/value required_field"},
		{`{"kind":"json","x":"a","value":"c"}`, " invalid_schema"},
		{`{"kind":"events","value":"c"}`, "/x required_field"},
		{`{"kind":"events","x":"a","y":"b","value":"c"}`, " invalid_schema"},
		{`{"kind":"service_status","x":"a"}`, "/value required_field"},
		{`{"kind":"service_status","x":"a","value":"c","warning":1}`, " invalid_schema"},
		{`{"kind":"timeline","x":"a","value":"c"}`, "/y required_field"},
		{`{"kind":"gantt","x":"a","y":"b"}`, "/value required_field"},
		{`{"kind":"calendar","x":"a","y":"b","value":"c","state":"d"}`, " invalid_schema"},
		{`{"kind":"state_history","x":"a","y":"b","value":"c"}`, "/state required_field"},
		{`{"kind":"stat","y":"b","state":"d"}`, "/state invalid_schema"},
		{`{"kind":"pivot","x":"a","y":"b"}`, "/value required_field"},
		{`{"kind":"pivot","x":"a","y":"b","value":"c","warning":1}`, " invalid_schema"},
		{`{"kind":"conditional_table","y":"a"}`, "/warning invalid_schema"},
		{`{"kind":"conditional_table","critical":2}`, "/y required_field"},
		{`{"kind":"conditional_table","y":"a","warning":1,"critical":1}`, "/critical invalid_schema"},
		{`{"kind":"conditional_table","y":"a","warning":1,"x":"b"}`, "/x invalid_schema"},
		{`{"kind":"stat","y":"a","bins":1}`, "/bins invalid_schema"},
		{`{"kind":"stat"}`, "/y required_field"},
		{`{"kind":"stat","y":"total","x":"city"}`, "/x invalid_schema"},
		{`{"kind":"kpi","y":"total","min":0}`, "/min invalid_schema"},
		{`{"kind":"sparkline","y":"total","max":10}`, "/max invalid_schema"},
		{`{"kind":"gauge","y":"total","warning":0,"critical":0}`, "/critical invalid_schema"},
		{`{"kind":"stat","y":"total","warning":1,"critical":0}`, "/critical invalid_schema"},
		{`{"kind":"bar_gauge","y":"total","max":0}`, "/max invalid_schema"},
		{`{"kind":"gauge","y":"total","min":100}`, "/min invalid_schema"},
		{`{"kind":"gauge","y":"total","min":9,"max":8}`, "/max invalid_schema"},
	} {
		raw := start + source + view + tc.settings + end
		_, res := dsl.ValidateDashboard([]byte(raw), dsl.ValidationContext{})
		require.Contains(
			t,
			fieldKeys(res.Fields),
			"/panels/0/visualization"+tc.path,
		)

		_, res = dsl.ValidateLibraryPanel(
			[]byte(`{` + view + tc.settings + `}`),
		)
		require.Contains(t, fieldKeys(res.Fields), "/visualization"+tc.path)
	}
}

func TestLibraryPanel(t *testing.T) {
	t.Parallel()

	const template = `{"title":"Заказы","visualization":{"kind":"table"}}`

	panel, result := dsl.ValidateLibraryPanel([]byte(template))
	require.True(t, result.Valid, result.Fields)
	require.Equal(t, "Заказы", panel.Title)

	for _, raw := range []string{
		`{"id":"local"}`, `{"layout":{}}`, `{"repeat":"city"}`, `{"title":null}`,
		`{"source":{"scope":"shared","node":"a","table":"a"}}`,
		`{"source":{"scope":"local","node":"a","table":"a"}}`,
		`{"visualization":{"kind":"line"}}`, `{"library":{}}`,
	} {
		_, result = dsl.ValidateLibraryPanel([]byte(raw))
		require.False(t, result.Valid, raw)
	}

	const document = `{"schema_version":2,"panels":[{"id":"a","title":"Заказы","library":{"id":"a1234567-0000-4000-8000-000000000001","version":1}}],"items":[{"panel":"a"}]}`

	doc, result := dsl.ValidateDashboard(
		[]byte(document),
		dsl.ValidationContext{},
	)
	require.True(t, result.Valid, result.Fields)
	require.Equal(t, int64(1), doc.Panels[0].Library.Version)

	for _, bad := range []string{strings.Replace(document, "a1234567", "a", 1), strings.Replace(document, `"version":1`, `"version":0`, 1)} {
		_, result = dsl.ValidateDashboard([]byte(bad), dsl.ValidationContext{})
		require.False(t, result.Valid)
	}
}
