package service

import (
	"testing"

	"prism/internal/dsl"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSourceSampleModes(t *testing.T) {
	for name, auto := range map[string]bool{
		"src.jira": true, "src.grafana_alerts": true, "src.prometheus": true, "src.zabbix": true,
		"src.postgres": false, "src.http": false, "src.appmetrica": false, "src.metabase": false,
	} {
		nodes := []dsl.Node{
			{
				Component:  name,
				Properties: []byte(`{"query":"up","card_uuid":"open"}`),
			},
		}
		require.Equal(t, auto, sampleAllowed(nodes, "auto"), name)
		require.True(t, sampleAllowed(nodes, "manual"), name)
		require.False(t, sampleAllowed(nodes, "unknown"), name)
	}

	for name, props := range map[string]string{
		"src.jira":       `{"query":"foo","card_uuid":" "}`,
		"src.prometheus": `{"query":" ","card_uuid":"foo"}`,
	} {
		nodes := []dsl.Node{{Component: name, Properties: []byte(props)}}
		require.False(t, sampleAllowed(nodes, "auto"), name)
	}

	for _, name := range []string{"xf.sql", "qa.assert", "snk.report", "src.unknown"} {
		require.False(
			t,
			sampleAllowed([]dsl.Node{{Component: name}}, "manual"),
			name,
		)
	}
}

// @D08 № 051/2.
func TestSampleBranchSources(t *testing.T) {
	nodes := []dsl.Node{
		{ID: "first", Component: "src.http"},
		{ID: "second", Component: "src.postgres"},
		{
			ID:        "target",
			Component: "xf.sql",
			Inputs:    []string{"first", "second"},
		},
	}
	a, b := uuid.New(), uuid.New()
	runs := map[string]uuid.UUID{"first": a, "second": b}
	require.True(t, sampleRunsAllowed(nodes, "target", runs))
	require.False(t, sampleRunsAllowed(nodes, "first", runs))

	for _, invalid := range []map[string]uuid.UUID{
		{},
		{"first": a},
		{"first": a, "second": uuid.Nil},
		{"first": a, "target": b},
		{"first": a, "second": b, "other": uuid.New()},
	} {
		require.False(t, sampleRunsAllowed(nodes, "target", invalid))
	}
}

func TestDatasetPreviewRequiresLiveSource(t *testing.T) {
	t.Parallel()

	nodes := []dsl.Node{
		{ID: "data", Component: dsl.DatasetSource},
		{ID: "out", Component: "xf.sql", Inputs: []string{"data"}},
	}
	require.False(t, sampleAllowed(nodes[:1], "manual"))
	require.False(t, sampleAllowed(nodes[:1], "auto"))
	require.False(
		t,
		sampleRunsAllowed(
			nodes,
			"out",
			map[string]uuid.UUID{"data": uuid.New()},
		),
	)
}
