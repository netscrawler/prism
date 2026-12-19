package dsl_test

import (
	"strings"
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestPreviewBranch(t *testing.T) {
	t.Parallel()

	const raw = `{"schema_version":2,"name":"","title":"","evaluation":"","recipients":["unknown"],"crons":["unknown"],
 "parameters":[{"name":"amount","type":"integer","minimum":1,"default":9007199254740993,"options_from":{"node":"draft","field":"x","table":"missing"}}],
 "nodes":[
 {"id":"draft","properties":null},
 {"id":"last","component":"xf.sql","inputs":["middle"],"properties":{"sql":"select * from middle"}},
 {"id":"incomplete","inputs":false},
 {"id":"middle","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select * from orders"}},
 ` + sourceNode + `]}`

	projected, indexes, result := dsl.PreviewBranch([]byte(raw), "last")
	require.True(t, result.Valid, result.Fields)
	require.Equal(t, []int{1, 3, 4}, indexes)
	require.NotContains(t, string(projected), "incomplete")
	require.Contains(t, string(projected), "9007199254740993")

	report, result := dsl.ValidateBranch(projected)
	require.True(t, result.Valid, result.Fields)
	require.Len(t, report.Nodes, 3)
	require.Empty(t, report.Recipients)
	require.Empty(t, report.Crons)
	require.Empty(t, report.Name)

	_, result = dsl.Validate(projected, dsl.ValidationContext{})
	require.Contains(
		t,
		fieldKeys(result.Fields),
		"/nodes missing_report_output",
	)

	_, result = dsl.ValidateBranch(
		[]byte(strings.Replace(string(projected), `"draft"`, `"orders"`, 1)),
	)
	require.Contains(
		t,
		fieldKeys(result.Fields),
		"/parameters/0/options_from/table unknown_options_table",
	)
}

func TestPreviewBranchEnvelope(t *testing.T) {
	t.Parallel()

	const draft = `{"id":"draft"}`

	for _, tc := range []struct {
		raw  []byte
		want string
	}{
		{reportDocument(draft), "/node_id unknown_node"},
		{[]byte(`{"schema_version":2,"queries":[],"nodes":[` + sourceNode + `]}`), "/queries unknown_field"},
		{reportDocument(draft, sourceNode, draft), "/nodes/2/id duplicate_node_id"},
		{reportDocument(sourceNode, `{}`), "/nodes/1/id invalid_node_id"},
		{[]byte(`{"schema_version":1,"nodes":[]}`), "/schema_version invalid_schema_version"},
		{[]byte(`{"schema_version":2,"nodes":[` + sourceNode + `],"x-ui":{"data":"` + strings.Repeat("x", 256<<10) + `"}}`), "/x-ui x_ui_too_large"},
	} {
		_, _, result := dsl.PreviewBranch(tc.raw, "orders")
		require.Equal(t, []string{tc.want}, fieldKeys(result.Fields))
	}
}

func TestValidateBranch(t *testing.T) {
	t.Parallel()

	const (
		sqlA     = `{"id":"a","component":"xf.sql","inputs":["b"],"properties":{"sql":"select 1"}}`
		sqlB     = `{"id":"b","component":"xf.sql","inputs":["a"],"properties":{"sql":"select 1"}}`
		conflict = `{"id":"a","component":"xf.sql","inputs":["orders","second"],"properties":{"sql":"select 1"}}`
	)

	sameOutput := strings.Replace(
		sourceNode,
		`"id": "orders"`,
		`"id":"second","output":"orders"`,
		1,
	)

	for _, tc := range []struct {
		target string
		raw    []byte
		want   []string
	}{
		{"a", reportDocument(sqlA, sqlB), []string{"/nodes/0/inputs cycle"}},
		{"a", reportDocument(sqlA), []string{"/nodes/0/inputs/0 unknown_input"}},
		{"a", reportDocument(sourceNode, sameOutput, conflict), []string{"/nodes/0/output table_name_conflict", "/nodes/1/output table_name_conflict"}},
		{"report", reportDocument(sourceNode, sinkNode("orders", "missing")), []string{"/nodes/1/properties/layout/rows/0/blocks/0/table unknown_table"}},
		{"report", reportDocument(`{"id":"orders","component":"src.http","properties":null}`, sinkNode("orders", "orders")), []string{"/nodes/0/properties invalid_type"}},
	} {
		projected, _, result := dsl.PreviewBranch(tc.raw, tc.target)
		require.True(t, result.Valid, result.Fields)

		_, result = dsl.ValidateBranch(projected)
		require.Equal(t, tc.want, fieldKeys(result.Fields))
	}
}
