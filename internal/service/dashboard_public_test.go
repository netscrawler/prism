package service

import (
	"encoding/json"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/store"

	"github.com/stretchr/testify/require"
)

func TestDashboardLinkValidation(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{{ID: "total"}},
		Tabs: []dsl.DashboardTab{
			{ID: "sales", Items: []dsl.DashboardItem{{Panel: "total"}}},
		},
		Variables: []dsl.DashboardVariable{
			{ID: "city", Type: "single", Source: new(dsl.DashboardSource)},
		},
	}
	require.NoError(t, validateDashboardLink(doc, DashboardLinkInput{
		Tabs:        []string{"sales"},
		Panels:      []string{"total"},
		FixedParams: map[string]json.RawMessage{"city": []byte(`"Omsk"`)},
	}, map[string][]string{"city": {"Omsk"}}))

	for _, input := range []DashboardLinkInput{
		{Tabs: []string{"unknown"}},
		{Panels: []string{"unknown"}},
		{FixedParams: map[string]json.RawMessage{"city": []byte(`"Perm"`)}},
	} {
		require.Error(t, validateDashboardLink(doc, input, nil))
	}
}

func TestDashboardLinkSelection(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "total", Actions: []dsl.DashboardAction{
				{Kind: "details"},
				{Kind: "explore"},
				{Kind: "tab", Target: "hiddenTab"},
				{Kind: "filter", Params: map[string]string{"city": "name"}},
				{Kind: "tab", Target: "sales"},
			}},
			{ID: "hiddenPanel", Title: "secret"},
			{ID: "other"},
			{ID: "global"},
		},
		Items: []dsl.DashboardItem{{Panel: "global"}},
		Tabs: []dsl.DashboardTab{
			{
				ID: "sales",
				Items: []dsl.DashboardItem{
					{
						Group: &dsl.DashboardGroup{
							ID:     "byCity",
							Repeat: "city",
							Panels: []string{"total", "other"},
						},
					},
				},
			},
			{
				ID:    "hiddenTab",
				Items: []dsl.DashboardItem{{Panel: "hiddenPanel"}},
			},
		},
		Variables: []dsl.DashboardVariable{
			{
				ID:      "city",
				Type:    "multi",
				Column:  "name",
				Scope:   "group",
				Target:  "byCity",
				Options: []string{"Omsk", "Perm"},
			},
			{
				ID:      "hiddenVariable",
				Type:    "single",
				Scope:   "tab",
				Target:  "hiddenTab",
				Options: []string{"secret"},
			},
			{
				ID:        "region",
				Type:      "text",
				Scope:     "dashboard",
				Exclude:   []string{"hiddenPanel"},
				DependsOn: map[string]string{"city": "name"},
			},
		},
	}
	input := DashboardLinkInput{
		Tabs:        []string{"sales"},
		Panels:      []string{"total", "global", "hiddenPanel"},
		FixedParams: map[string]json.RawMessage{"city": []byte(`["Omsk"]`)},
	}
	query := DashboardQuery{}
	policy := dashboardPolicy{DashboardLinkInput: input}
	require.NoError(t, policy.restrict(&doc, &query))
	require.Len(t, doc.Tabs, 1)
	require.Equal(t, []string{"total"}, doc.Tabs[0].Items[0].Group.Panels)
	require.Len(t, doc.Panels, 2)
	require.Equal(t, "global", doc.Panels[1].ID)
	require.Len(t, doc.Variables, 2)

	for _, id := range []string{"hiddenPanel", "other"} {
		_, err := prepareDashboardGraphs(
			t.Context(),
			nil,
			store.RunSnapshots{},
			doc,
			DashboardQuery{Panels: []string{id}},
			nil,
		)
		require.Error(t, err)
	}

	results := map[string]DashboardPanelResult{
		"total": {
			Data: &table.Table{
				Columns: []table.Column{{Name: "name", Type: table.String}},
				Rows:    [][]any{{"Omsk"}, {"Perm"}},
			},
		},
	}
	result, err := dashboardSelection(
		t.Context(),
		time.UTC,
		doc,
		query,
		results,
	)
	require.NoError(t, err)

	forbidden := "Perm"

	query.Repeat = &DashboardRepeat{ID: "city", Value: &forbidden}
	_, err = dashboardSelection(t.Context(), time.UTC, doc, query, results)
	require.Error(t, err)

	result.Filters = dashboardFilterFields(doc.Variables)
	policy.sanitize(result)
	require.Len(t, result.Filters, 1)
	require.Empty(t, result.Filters[0].DependsOn)
	require.Empty(t, result.Filters[0].Exclude)
	require.Equal(t, map[string][]string{"city": {"Omsk"}}, result.Options)
	require.False(t, result.AllowExport)

	panel := result.Panels["total"]
	require.Nil(t, panel.Data)
	require.Equal(
		t,
		[]dsl.DashboardAction{{Kind: "tab", Target: "sales"}},
		panel.Actions,
	)
	require.Equal(t, [][]string{{"Omsk"}}, panel.Visualization.Rows)

	query = DashboardQuery{
		Values: map[string]json.RawMessage{"city": []byte(`["Perm"]`)},
	}
	require.Error(t, policy.restrict(&doc, &query))
}

func TestDashboardLinkOnlyGlobal(t *testing.T) {
	t.Parallel()

	group := &dsl.DashboardGroup{
		ID:     "byStore",
		Repeat: "store",
		Panels: []string{"total", "branches"},
	}
	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "total", Actions: []dsl.DashboardAction{{Kind: "details"}}},
			{ID: "branches"},
			{ID: "note"},
		},
		Items: []dsl.DashboardItem{{Group: group}},
		Tabs: []dsl.DashboardTab{
			{ID: "notes", Items: []dsl.DashboardItem{{Panel: "note"}}},
		},
		Variables: []dsl.DashboardVariable{
			{
				ID:      "store",
				Type:    "single",
				Scope:   "panel",
				Target:  "branches",
				Options: []string{"north"},
			},
		},
	}
	policy := dashboardPolicy{
		Panels:         []string{"total"},
		AllowExport:    true,
		AllowDrilldown: true,
	}
	require.NoError(t, policy.restrict(&doc, &DashboardQuery{}))
	require.Empty(t, doc.Tabs)
	require.Empty(t, doc.Variables)
	require.Empty(t, group.Repeat)
	require.Len(t, doc.Panels[0].Actions, 1)

	result := &DashboardResult{}
	policy.sanitize(result)
	require.True(t, result.AllowExport)
}
