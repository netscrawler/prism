package dataset

import (
	"encoding/json/v2"
	"testing"

	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReportExtraction(t *testing.T) {
	t.Parallel()

	const raw = `{"schema_version":2,"name":"report","title":"Report","evaluation":"true","x-ui":{"zoom":1},
	"parameters":[{"name":"city","type":"string","options_from":{"node":"lua","table":"cities","field":"city"}},
	              {"name":"region","type":"string","options_from":{"node":"dataset_1","field":"region"}}],
	"nodes":[
	{"id":"orders","component":"src.http","properties":{"card_uuid":"https://example.test/orders"}},
	{"id":"lua","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"sales"},{"name":"cities"}]}},
	{"id":"dataset_1","component":"xf.sql","inputs":["lua"],"properties":{"sql":"select * from sales"}},
	{"id":"report","component":"snk.report","inputs":["dataset_1","lua"],"properties":{
		"title":"Report","formats":["csv"],"layout":{"page":{"orientation":"portrait"},
		"rows":[{"blocks":[{"id":"data","type":"table","w":12,"table":"sales"}]}]}}}]}`

	report, result := dsl.Validate([]byte(raw), dsl.ValidationContext{})
	require.True(t, result.Valid, "%+v", result.Fields)

	nodes := []string{"lua", "orders"}
	outputs := []dsl.DatasetOutput{
		{Node: "lua", Table: "cities"},
		{Node: "lua", Table: "sales"},
	}
	original, err := json.Marshal(report)
	require.NoError(t, err)

	for _, selection := range [][]string{nil, {"lua"}, {"orders", "lua", "missing"}, {"orders", "lua", "orders"}, {"orders", "lua", "dataset_1", "report"}} {
		_, err = FromReport(report, selection, outputs)
		require.Error(t, err, "%v", selection)
	}

	for _, bad := range [][]dsl.DatasetOutput{nil, {{Node: "lua", Table: "absent"}}, {{Node: "dataset_1", Table: "dataset_1"}}} {
		_, err = FromReport(report, nodes, bad)
		require.Error(t, err)
	}

	d, err := FromReport(report, nodes, outputs)
	require.NoError(t, err)
	require.Equal(t, report.Nodes[:2], d.Nodes)
	require.Nil(t, d.Parameters[1].OptionsFrom)
	require.Equal(t, report.Parameters[0], d.Parameters[0])

	id := uuid.New()

	d.Nodes[1].Properties = []byte(
		`{"outputs":[{"name":"sales"},{"name":"cities"}],"script":"return {}"}`,
	)

	got, err := Extract(report, nodes, id, d)
	require.NoError(t, err)
	require.Len(t, got.Nodes, 4)
	require.Equal(t, report.XUI, got.XUI)
	require.Equal(t, report.Parameters[1], got.Parameters[1])
	require.Equal(t, got.Nodes[1].ID, got.Parameters[0].OptionsFrom.Node)
	require.Equal(
		t,
		[]string{got.Nodes[0].ID, got.Nodes[1].ID},
		got.Nodes[2].Inputs,
	)
	require.Equal(
		t,
		append([]string{"dataset_1"}, got.Nodes[2].Inputs...),
		got.Nodes[3].Inputs,
	)

	for i, table := range []string{"sales", "cities"} {
		node := got.Nodes[i]
		require.Equal(t, dsl.DatasetSource, node.Component)
		require.Equal(t, table, node.EffectiveOutput())
		require.JSONEq(
			t,
			`{"dataset_id":"`+id.String()+`","table":"`+table+`","references":{"city":"city","region":"region"}}`,
			string(node.Properties),
		)
	}

	encoded, err := json.Marshal(got)
	require.NoError(t, err)

	_, result = dsl.Validate(encoded, dsl.ValidationContext{})
	require.True(t, result.Valid, "%+v", result.Fields)

	d.Outputs = outputs[:1]
	_, err = Extract(report, nodes, id, d)
	require.Error(t, err)

	d.Outputs = outputs
	d.Parameters[0].Name = "other"
	_, err = Extract(report, nodes, id, d)
	require.Error(t, err)

	d.Parameters[0].Name = "city"
	d.Nodes[1].Properties = []byte(
		`{"outputs":[{"name":"sales"},{"name":"cities"}],"script":"return 1"}`,
	)
	_, err = Extract(report, nodes, id, d)
	require.Error(t, err)

	after, err := json.Marshal(report)
	require.NoError(t, err)
	require.Equal(t, original, after)
}

func TestExtractionOptions(t *testing.T) {
	t.Parallel()

	report, err := dsl.Parse([]byte(`{"schema_version":2,
	"parameters":[{"name":"city","type":"string","options_from":{"node":"lua","field":"city"}}],
	"nodes":[
	{"id":"orders","component":"src.http","properties":{"card_uuid":"https://example.test/orders"}},
	{"id":"lua","component":"xf.lua","inputs":["orders"],"properties":{"script":"return {}","outputs":[{"name":"cities","columns":[{"name":"city","type":"string"}]}]}},
	{"id":"options","component":"xf.sql","inputs":["lookup"],"properties":{"sql":"select * from lookup"}},
	{"id":"lookup","component":"xf.sql","inputs":["lua"],"properties":{"sql":"select * from cities"}},
	{"id":"other","component":"src.http","properties":{"card_uuid":"https://example.test/other"}}]}`))
	require.NoError(t, err)

	nodes := []string{"orders", "lua"}
	outputs := []dsl.DatasetOutput{
		{
			Node:    "lua",
			Table:   "cities",
			Columns: []table.Column{{Name: "city", Type: table.Integer}},
		},
	}

	_, err = FromReport(report, nodes, outputs)
	require.Error(t, err)

	outputs[0].Columns[0].Type = table.String

	p := &report.Parameters[0]

	p.OptionsFrom.Field = "missing"
	_, err = FromReport(report, nodes, outputs)
	require.Error(t, err)

	report.Nodes[1].Properties = []byte(
		`{"script":"return {}","outputs":[{"name":"cities"}]}`,
	)
	_, err = FromReport(report, nodes, outputs)
	require.Error(t, err)

	p.OptionsFrom.Field = "city"
	p.Required = true

	for _, src := range []string{"lua", "options", "other"} {
		p.OptionsFrom.Node = src

		d, copyErr := FromReport(report, nodes, outputs)
		require.NoError(t, copyErr)

		_, err = Extract(report, nodes, uuid.New(), d)
		if src == "other" {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}

	p.OptionsFrom.Node = "options"
	p.Default = []byte(`"Moscow"`)

	d, err := FromReport(report, nodes, outputs)
	require.NoError(t, err)

	_, err = Extract(report, nodes, uuid.New(), d)
	require.NoError(t, err)
}
