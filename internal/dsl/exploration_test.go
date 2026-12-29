package dsl_test

import (
	"encoding/json/v2"
	"testing"

	"prism/internal/dsl"

	"github.com/stretchr/testify/require"
)

func TestExplorationRoundTrip(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{
		`{"schema_version":2,"tabs":[{"id":"empty"}]}`,
		`{"schema_version":2,"name":"Продажи","description":"Динамика","notes":"",
 "active_tab":"b","display":{"catalog_collapsed":true,"width":303},
 "tabs":[{"id":"a","title":"По регионам","state":{"fullscreen":false},"active_view":"data",
 "sources":[{"id":"data","kind":"jira","settings":{"connection":"tasks"}}],
 "parameters":[{"id":"data","value":9007199254740993},{"id":"empty","value":null},
 {"id":"text","value":""},{"id":"list","value":[]},{"id":"obj","value":{}}],
 "steps":[{"id":"data","mode":"builder","execution":"source","sources":["data"],
 "parameters":["data"],"query":{"jql":"project = X"}},
 {"id":"sql","mode":"sql","execution":"duckdb","inputs":["data"],"query":"SELECT * FROM data"}],
 "views":[{"id":"data","step":"sql","kind":"table","settings":{}},
 {"id":"trend","step":"sql","kind":"chart","settings":{"kind":"line"}},
 {"id":"stats","step":"sql","kind":"statistics"},{"id":"raw","step":"sql","kind":"json"}]},
 {"id":"b","sources":[{"id":"data","kind":"file","settings":{}}],
 "parameters":[{"id":"data","value":false}],"steps":[
 {"id":"data","mode":"pipeline","execution":"duckdb","sources":["data"],"parameters":["data"],"query":[]},
 {"id":"sort","mode":"transform","execution":"duckdb","inputs":["data"],"query":{"column":"x"}}],
 "views":[{"id":"data","step":"sort","kind":"table"}]},
 {"id":"c","sources":[],"steps":[],"parameters":[],"views":[],"state":{}}]}`,
	} {
		doc, result := dsl.ValidateExploration([]byte(raw))
		require.True(t, result.Valid, "%+v", result.Fields)

		encoded, err := json.Marshal(doc)
		require.NoError(t, err)
		require.JSONEq(t, raw, string(encoded))

		restored, result := dsl.ValidateExploration(encoded)
		require.True(t, result.Valid, "%+v", result.Fields)
		require.Equal(t, doc, restored)

		if doc.Name != nil {
			require.Equal(
				t,
				"9007199254740993",
				string(restored.Tabs[0].Parameters[0].Value),
			)
		}
	}
}

func TestExplorationInvalid(t *testing.T) {
	t.Parallel()

	const (
		step   = `"id":"x","mode":"sql","execution":"source"`
		prefix = `{"schema_version":2,"tabs":[{"id":"a","sources":[{"id":"x","kind":"file"}],"parameters":[{"id":"x"}],"steps":[{` + step + `}],"views":[{"id":"x","step":"x","kind":"table"}]},{"id":"b",`
	)

	for _, tc := range []struct{ raw, path string }{
		{`{"schema_version":1,"tabs":[]}`, "/schema_version"},
		{`{"schema_version":2,"tabs":[]}`, "/tabs"},
		{`{"schema_version":2,"active_tab":"x","tabs":[{"id":"a"}]}`, "/active_tab"},
		{`{"schema_version":2,"tabs":[{"id":"a"},{"id":"a"}]}`, "/tabs/1/id"},
		{`{"schema_version":2,"tabs":[{"id":"BAD"}]}`, "/tabs/0/id"},
		{prefix + `"state":null}]}`, "/tabs/1/state"},
		{prefix + `"other":{}}]}`, "/tabs/1/other"},
		{prefix + `"steps":true}]}`, "/tabs/1/steps"},
		{prefix + `"active_view":"x"}]}`, "/tabs/1/active_view"},
		{prefix + `"sources":[{"id":"x","kind":"a"},{"id":"x","kind":"b"}]}]}`, "/tabs/1/sources/1/id"},
		{prefix + `"parameters":[{"id":"x"},{"id":"x"}]}]}`, "/tabs/1/parameters/1/id"},
		{prefix + `"steps":[{` + step + `},{` + step + `}]}]}`, "/tabs/1/steps/1/id"},
		{prefix + `"steps":[{` + step + `}],"views":[{"id":"v","step":"x","kind":"json"},{"id":"v","step":"x","kind":"table"}]}]}`, "/tabs/1/views/1/id"},
		{prefix + `"steps":[{"id":"x","mode":"bad","execution":"source"}]}]}`, "/tabs/1/steps/0/mode"},
		{prefix + `"steps":[{"id":"x","mode":"sql","execution":"bad"}]}]}`, "/tabs/1/steps/0/execution"},
		{prefix + `"views":[{"id":"v","step":"x","kind":"bad"}]}]}`, "/tabs/1/views/0/kind"},
		{prefix + `"views":[{"id":"v","step":"x","kind":"table"}]}]}`, "/tabs/1/views/0/step"},
		{prefix + `"steps":[{` + step + `,"sources":["x"]}]}]}`, "/tabs/1/steps/0/sources/0"},
		{prefix + `"steps":[{` + step + `,"parameters":["x"]}]}]}`, "/tabs/1/steps/0/parameters/0"},
		{prefix + `"steps":[{` + step + `,"inputs":["x"]}]}]}`, "/tabs/1/steps/0/inputs/0"},
		{prefix + `"steps":[{"id":"y","mode":"sql","execution":"source","inputs":["x"]},{` + step + `}]}]}`, "/tabs/1/steps/0/inputs/0"},
	} {
		doc, result := dsl.ValidateExploration([]byte(tc.raw))
		require.Zero(t, doc)
		require.False(t, result.Valid)
		require.Len(t, result.Fields, 1, "%+v", result.Fields)
		require.Equal(t, tc.path, result.Fields[0].Path)
		require.NotEmpty(t, result.Fields[0].Code)
	}
}
