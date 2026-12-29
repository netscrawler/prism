package service

import (
	"encoding/json"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestDashboardSnapshotSelection(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Items: []dsl.DashboardItem{{Panel: "note"}},
		Tabs: []dsl.DashboardTab{
			{
				ID: "first",
				Items: []dsl.DashboardItem{{Group: &dsl.DashboardGroup{
					ID:        "cities",
					Repeat:    "city",
					Collapsed: true,
					Panels:    []string{"sales", "hidden"},
				}}},
			},
			{ID: "second", Items: []dsl.DashboardItem{{Panel: "total"}}},
		},
		Panels: []dsl.DashboardPanel{
			{ID: "note", Static: new(dsl.DashboardStatic)},
			{
				ID:         "sales",
				Title:      "Продажи",
				Layout:     &dsl.DashboardLayout{W: 4, H: 2},
				Responsive: dsl.DashboardResponsive{"phone": {Order: new(1)}},
				Actions:    []dsl.DashboardAction{{Kind: "details"}},
			},
			{
				ID: "hidden",
				Responsive: dsl.DashboardResponsive{
					"phone": {Hidden: new(true)},
				},
			},
			{ID: "total"},
		},
		Variables: []dsl.DashboardVariable{
			{
				ID:      "city",
				Type:    "multi",
				Scope:   "group",
				Target:  "cities",
				Column:  "city",
				Options: []string{"A", "B", "C"},
			},
		},
	}
	q := DashboardQuery{export: &DashboardExportRequest{Device: "phone"}}

	doc.Panels[3].Responsive = doc.Panels[2].Responsive
	q.export.Tabs = []string{"first", "second"}
	require.Error(t, selectSnapshot(doc, &q))

	q.export.Tabs = nil

	input := DashboardLinkInput{
		Tabs:        []string{"first"},
		FixedParams: map[string]json.RawMessage{"city": []byte(`["A","C"]`)},
	}
	policy := dashboardPolicy{DashboardLinkInput: input}
	require.NoError(t, policy.restrict(&doc, &q))

	results := map[string]DashboardPanelResult{
		"note": {Static: doc.Panels[0].Static},
		"sales": {Data: &table.Table{
			Columns: []table.Column{{Name: "city", Type: table.String}},
			Rows:    [][]any{{"A"}, {"B"}, {"C"}},
		}},
	}
	require.NoError(t, selectSnapshot(doc, &q))
	require.ElementsMatch(t, []string{"note", "sales"}, q.Panels)

	result, err := q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.NoError(t, err)
	require.Equal(t, doc.Items, result.Items)
	require.NotNil(t, result.Panels["note"].Static)
	require.Len(t, result.Tabs, 1)
	require.Len(t, result.Tabs[0].Items, 2)
	require.Len(t, result.Panels, 3)

	for i, city := range []string{"A", "C"} {
		group := result.Tabs[0].Items[i].Group
		require.Equal(t, "cities · "+city, group.ID)
		require.False(t, group.Collapsed)
		require.Len(t, group.Panels, 1)

		key := group.Panels[0]
		require.Equal(t, "Продажи · "+city, result.Titles[key])
		require.Equal(t, 4, result.Layout[key].W)
		require.Equal(t, 1, *result.Responsive[key]["phone"].Order)

		panel := result.Panels[key]
		require.Nil(t, panel.Actions)
		require.Nil(t, panel.Data)
		require.Equal(t, [][]string{{city}}, panel.Visualization.Rows)
	}

	q.export.Tabs = []string{"first"}
	require.NoError(t, selectSnapshot(doc, &q))
	require.Equal(t, []string{"sales"}, q.Panels)

	result, err = q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.NoError(t, err)
	require.Empty(t, result.Items)
	require.Len(t, result.Panels, 2)

	q.export.Tabs = []string{"first", "second"}
	require.Error(t, selectSnapshot(doc, &q))

	q.export.Tabs = nil
	for _, id := range []string{"hidden", "total", "unknown", "sales"} {
		q.export.Panels = []DashboardExportPanel{{ID: id}}
		require.Error(t, selectSnapshot(doc, &q))
	}

	repeat := &DashboardRepeat{ID: "city", Value: new("C")}

	q.export.Panels = []DashboardExportPanel{{ID: "sales", Repeat: repeat}}
	require.NoError(t, selectSnapshot(doc, &q))

	result, err = q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	require.Empty(t, result.Tabs)
	require.Empty(t, result.Layout)
	require.Empty(t, result.Responsive)
	require.Len(t, result.Panels, 1)
	require.Equal(t, "Продажи · C", result.Titles[result.Items[0].Panel])

	repeat.Value = new("B")
	_, err = q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.Error(t, err)
}

func TestDashboardSnapshotPanelRepeats(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Items:  []dsl.DashboardItem{{Panel: "sales"}},
		Panels: []dsl.DashboardPanel{{ID: "sales", Repeat: "city"}},
		Variables: []dsl.DashboardVariable{{
			ID: "city", Type: "single", Scope: "dashboard", Column: "city",
			Source: new(dsl.DashboardSource), OptionColumn: "city",
		}},
	}
	q := DashboardQuery{export: &DashboardExportRequest{}}
	require.NoError(t, selectSnapshot(doc, &q))

	data := &table.Table{
		Columns: []table.Column{{Name: "city", Type: table.String}},
	}
	for _, city := range []string{"A", "A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K"} {
		data.Rows = append(data.Rows, []any{city})
	}

	results := map[string]DashboardPanelResult{
		"sales":              {Data: data},
		optionTarget("city"): {Data: data},
	}
	result, err := q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.NoError(t, err)
	require.Len(t, result.Items, 10)
	require.Len(t, result.Panels, 10)
	require.Equal(t, "sales · J", result.Titles[result.Items[9].Panel])

	results[optionTarget("city")] = DashboardPanelResult{
		Error: dashboardPanelError,
	}
	_, err = q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.Error(t, err)

	results[optionTarget("city")] = DashboardPanelResult{Data: data}
	results["sales"] = DashboardPanelResult{Error: dashboardPanelError}
	_, err = q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.Error(t, err)
}

func TestSnapshotEmptyPanel(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{{ID: "empty"}},
		Items:  []dsl.DashboardItem{{Panel: "empty"}},
	}
	q := DashboardQuery{export: &DashboardExportRequest{Format: "html"}}
	require.NoError(t, selectSnapshot(doc, &q))

	result, err := q.snapshotResult(
		t.Context(),
		time.UTC,
		doc,
		map[string]DashboardPanelResult{"empty": {}},
	)
	require.NoError(t, err)
	require.Contains(t, result.Panels, "empty")
}

func TestSnapshotRejectsMissingTabAfterRepeat(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "note"},
			{ID: "sales", Repeat: "city"},
		},
		Tabs: []dsl.DashboardTab{
			{ID: "first", Items: []dsl.DashboardItem{{Panel: "note"}}},
			{ID: "second", Items: []dsl.DashboardItem{{Panel: "sales"}}},
		},
		Variables: []dsl.DashboardVariable{
			{
				ID:           "city",
				Type:         "single",
				Scope:        "dashboard",
				Column:       "city",
				Source:       new(dsl.DashboardSource),
				OptionColumn: "city",
			},
		},
	}
	q := DashboardQuery{
		export: &DashboardExportRequest{
			Format: "pdf",
			Tabs:   []string{"first", "second"},
		},
	}
	require.NoError(t, selectSnapshot(doc, &q))

	results := map[string]DashboardPanelResult{
		"note": {},
		optionTarget("city"): {
			Data: &table.Table{
				Columns: []table.Column{{Name: "city", Type: table.String}},
			},
		},
	}
	_, err := q.snapshotResult(t.Context(), time.UTC, doc, results)
	require.Error(t, err)
}
