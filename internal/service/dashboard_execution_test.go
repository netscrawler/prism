package service

import (
	"encoding/json"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/export/table"
	"prism/internal/pipeline"
	"prism/internal/store"

	"github.com/stretchr/testify/require"
)

func TestDashboardPanelResults(t *testing.T) {
	t.Parallel()

	data := &table.Table{Rows: [][]any{{1}}}
	nodes := map[string]*pipeline.NodeResult{
		"total": {Tables: map[string]*table.Table{"sales": data}},
		"jira":  {Status: pipeline.Failed, Warning: "secret"},
	}
	src := dsl.DashboardSource{Node: "total", Table: "sales"}
	now := time.Now()

	require.Same(
		t,
		data,
		dashboardPanelResult(nodes, src, time.Time{}).Data,
	)
	require.Equal(
		t,
		DashboardPanelResult{Data: data, Warning: pipeline.DatasetStaleWarning},
		dashboardPanelResult(nodes, src, now.Add(time.Minute)),
	)

	for _, r := range []DashboardPanelResult{
		dashboardPanelResult(nodes, dsl.DashboardSource{Node: "jira", Table: "sales"}, time.Time{}),
		dashboardPanelResult(nodes, dsl.DashboardSource{Node: "total", Table: "other"}, time.Time{}),
		dashboardPanelResult(nil, src, time.Time{}),
	} {
		require.Nil(t, r.Data)
		require.NotEmpty(t, r.Error)
		require.NotContains(t, r.Error, "secret")
		require.Empty(t, r.Warning)
	}
}

func TestDashboardDeadline(t *testing.T) {
	t.Parallel()

	now := time.Now()
	nodes := []dsl.Node{
		{ID: "total", Inputs: []string{"join"}},
		{ID: "join", Inputs: []string{"a", "b"}},
		{ID: "separate"},
	}
	deadlines := map[string]time.Time{"a": now.Add(time.Minute), "b": now}
	require.Equal(t, now, dashboardDeadline(nodes, "total", deadlines))
	require.Zero(t, dashboardDeadline(nodes, "separate", deadlines))
}

func TestPrepareDashboardGraphs(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Nodes: []dsl.Node{{ID: "sales", Component: "xf.sql"}},
		Panels: []dsl.DashboardPanel{
			{ID: "heading"},
			{ID: "separator", Static: &dsl.DashboardStatic{Kind: "divider"}},
			{
				ID:     "first",
				Source: &dsl.DashboardSource{Scope: "shared", Node: "sales"},
			},
			{
				ID:     "second",
				Source: &dsl.DashboardSource{Scope: "shared", Node: "sales"},
			},
			{
				ID:     "missing",
				Source: &dsl.DashboardSource{Scope: "local", Node: "sales"},
				Nodes: []dsl.Node{
					{
						ID:         "sales",
						Component:  "src.postgres",
						Properties: []byte(`{"connection":"missing"}`),
					},
				},
			},
		},
	}
	results := make(map[string]DashboardPanelResult)
	graphs, err := prepareDashboardGraphs(
		t.Context(),
		nil,
		store.RunSnapshots{},
		doc,
		DashboardQuery{},
		results,
	)
	require.NoError(t, err)
	require.Len(t, graphs, 1)
	require.Len(t, graphs[0].panels, 2)
	require.Equal(
		t,
		map[string]DashboardPanelResult{
			"heading":   {},
			"separator": {Static: doc.Panels[1].Static},
			"missing":   {Error: dashboardPanelError},
		},
		results,
	)
}

func TestPostgresDashboardDatasetTimeout(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager

	m.timeout = time.Second

	run, err := m.planDataset(f.viewer, f.child, DatasetQuery{Table: "orders"})
	require.NoError(t, err)

	// Коллектор набора не получает сигнал завершения и ждёт до тайм-аута.
	graph := dashboardGraph{
		datasets: map[string]datasetRun{"slow": run},
		panels: []dsl.DashboardPanel{
			{
				ID:     "a",
				Source: &dsl.DashboardSource{Node: "slow", Table: "slow"},
			},
			{
				ID:     "b",
				Source: &dsl.DashboardSource{Node: "fast", Table: "fast"},
			},
		},
		targets: []string{"slow", "fast"},
	}

	graph.snap.DSL.Nodes = []dsl.Node{
		{ID: "slow", Component: dsl.DatasetSource},
		{
			ID:         "fast",
			Component:  "xf.sql",
			Properties: []byte(`{"sql":"select 1 as id"}`),
		},
	}

	results := make(map[string]DashboardPanelResult)
	graph.execute(t.Context(), m, results, make(map[string]time.Time))
	require.EqualValues(t, 1, f.collector.calls.Load())
	require.Equal(t, dashboardPanelError, results["a"].Error)
	require.NotNil(t, results["b"].Data)
}

func TestDashboardOptionExpiry(t *testing.T) {
	t.Parallel()

	data := &table.Table{
		Columns: []table.Column{{Name: "city", Type: table.String}},
		Rows:    [][]any{{"Omsk"}},
	}
	key := optionTarget("city")
	raw := map[string]DashboardPanelResult{
		key: {Data: data, Warning: pipeline.DatasetStaleWarning},
		"a": {Data: data},
		"b": {Data: data},
	}
	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{{ID: "a"}, {ID: "b"}},
		Variables: []dsl.DashboardVariable{
			{
				ID:           "city",
				Scope:        "panel",
				Target:       "a",
				Type:         "single",
				Column:       "city",
				Source:       &dsl.DashboardSource{},
				OptionColumn: "city",
			},
		},
	}
	got, err := dashboardSelection(
		t.Context(),
		time.UTC,
		doc,
		DashboardQuery{},
		raw,
	)
	require.NoError(t, err)
	require.Equal(t, pipeline.DatasetStaleWarning, got.OptionWarnings["city"])

	values := map[string]json.RawMessage{"city": []byte(`"Perm"`)}

	selectPanels := func() (*DashboardResult, error) {
		return dashboardSelection(
			t.Context(),
			time.UTC,
			doc,
			DashboardQuery{Values: values},
			raw,
		)
	}

	got, err = selectPanels()
	require.Error(t, err)

	got, err = finishDashboard(
		selectPanels,
		raw,
		map[string]time.Time{key: time.Now()},
		got,
		err,
	)
	require.NoError(t, err)
	require.Empty(t, got.Options)
	require.Empty(t, got.OptionWarnings)
	require.Equal(t, dashboardPanelError, got.Panels["a"].Error)
	require.Same(t, data, got.Panels["b"].Data)
}

func TestDashboardFilteredVisualization(t *testing.T) {
	t.Parallel()

	data := &table.Table{
		Columns: []table.Column{
			{Name: "city", Type: table.String},
			{Name: "total", Type: table.Integer},
		},
		Rows: [][]any{{"Omsk", 1}, {"Perm", 2}},
	}
	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "all"},
			{
				ID: "badLogs",
				Visualization: &dsl.DashboardVisualization{
					Kind: "logs", X: "city", Y: "total", Value: "missing",
				},
			},
			{
				ID: "badMap",
				Visualization: &dsl.DashboardVisualization{
					Kind: "map", X: "city", Y: "total", Value: "city",
				},
			},
			{
				ID: "badTime",
				Visualization: &dsl.DashboardVisualization{
					Kind: "timeline", X: "city", Y: "total", Value: "city",
				},
			},
			{
				ID: "badPivot",
				Visualization: &dsl.DashboardVisualization{
					Kind: "pivot", X: "city", Y: "missing", Value: "total",
				},
			},
			{
				ID: "badConditional",
				Visualization: &dsl.DashboardVisualization{
					Kind: "conditional_table", Y: "city", Warning: new(0.0),
				},
			},
			{
				ID: "badFlow",
				Visualization: &dsl.DashboardVisualization{
					Kind: "sankey", X: "city", Y: "missing", Value: "total",
				},
			},
			{
				ID: "badBubble",
				Visualization: &dsl.DashboardVisualization{
					Kind: "bubble", X: "total", Y: "total", Size: "missing",
				},
			},
			{
				ID: "gauge",
				Visualization: &dsl.DashboardVisualization{
					Kind:    "gauge",
					Y:       "total",
					Warning: new(0.0),
				},
			},
			{
				ID: "badStat",
				Visualization: &dsl.DashboardVisualization{
					Kind: "stat",
					Y:    "city",
				},
			},
			{
				ID: "missingKPI",
				Visualization: &dsl.DashboardVisualization{
					Kind: "kpi",
					Y:    "unknown",
				},
			},
			{
				ID: "one",
				Visualization: &dsl.DashboardVisualization{
					Kind: "line",
					X:    "city",
					Y:    "total",
				},
			},
			{
				ID: "missingSeries",
				Visualization: &dsl.DashboardVisualization{
					Kind: "area",
					X:    "city",
					Series: []layout.Series{
						{Field: "total"},
						{Field: "missing"},
					},
				},
			},
			{
				ID: "missing",
				Visualization: &dsl.DashboardVisualization{
					Kind: "line",
					X:    "secret",
					Y:    "total",
				},
			},
			{
				ID: "invalid",
				Visualization: &dsl.DashboardVisualization{
					Kind: "line",
					X:    "city",
					Y:    "city",
				},
			},
		},
		Variables: []dsl.DashboardVariable{
			{
				ID:     "city",
				Scope:  "panel",
				Target: "one",
				Type:   "single",
				Column: "city",
			},
		},
	}
	raw := map[string]DashboardPanelResult{}

	for _, p := range doc.Panels {
		raw[p.ID] = DashboardPanelResult{
			Data:    data,
			Warning: pipeline.DatasetStaleWarning,
		}
	}

	values := map[string]json.RawMessage{"city": []byte(`"Perm"`)}
	got, err := dashboardSelection(
		t.Context(),
		time.UTC,
		doc,
		DashboardQuery{Values: values},
		raw,
	)
	require.NoError(t, err)

	all := got.Panels["all"]
	require.Same(t, data, all.Data)
	require.Equal(
		t,
		[][]string{{"Omsk", "1"}, {"Perm", "2"}},
		all.Visualization.Rows,
	)

	one := got.Panels["one"]
	require.Equal(t, pipeline.DatasetStaleWarning, one.Warning)
	require.Equal(t, [][]any{{"Perm", 2}}, one.Data.Rows)
	require.Len(t, one.Visualization.Points, 1)
	require.Equal(t, "Perm", one.Visualization.Points[0].X)
	require.Len(t, data.Rows, 2)

	gauge := got.Panels["gauge"].Visualization
	require.NotNil(t, gauge)
	require.Equal(t, 2, gauge.Value)
	require.Equal(t, new(0.0), gauge.Warning)
	require.Equal(t, new(0.0), gauge.Min)
	require.Equal(t, new(100.0), gauge.Max)

	for _, key := range []string{"missing", "invalid", "badStat", "missingKPI", "missingSeries", "badBubble", "badFlow", "badLogs", "badMap", "badTime", "badPivot", "badConditional"} {
		require.Equal(
			t,
			DashboardPanelResult{Error: dashboardPanelError},
			got.Panels[key],
		)
	}
}
