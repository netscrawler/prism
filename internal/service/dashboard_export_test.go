package service

import (
	"encoding/json"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/export/table"

	"github.com/stretchr/testify/require"
)

func TestDashboardExportSelection(t *testing.T) {
	t.Parallel()

	doc := dsl.Dashboard{
		Panels: []dsl.DashboardPanel{
			{ID: "sales", Title: "Продажи", Source: new(dsl.DashboardSource)},
			{ID: "all", Source: new(dsl.DashboardSource)},
			{ID: "note", Static: new(dsl.DashboardStatic)},
		},
		Tabs: []dsl.DashboardTab{{ID: "main", Items: []dsl.DashboardItem{
			{
				Group: &dsl.DashboardGroup{
					ID:     "group",
					Repeat: "city",
					Panels: []string{"sales"},
				},
			},
			{Panel: "all"},
			{Panel: "note"},
		}}},
		Variables: []dsl.DashboardVariable{
			{
				ID:      "city",
				Type:    "multi",
				Column:  "city",
				Scope:   "group",
				Target:  "group",
				Options: []string{"A", "B", "C"},
			},
		},
	}
	data := &table.Table{
		Columns: []table.Column{{Name: "city", Type: table.String}},
		Rows:    [][]any{{"A"}, {"B"}, {"C"}},
	}
	results := map[string]DashboardPanelResult{
		"sales": {
			Data: data,
		},
		"all":  {Data: data},
		"note": {Static: doc.Panels[2].Static},
	}

	view := DashboardResult{AllowExport: true}
	view.setLayout(doc.Panels, false)
	require.Equal(t, []string{"sales", "all"}, view.ExportPanels)
	require.Empty(t, view.DataPanels)

	var layout DashboardResult

	layout.setLayout(doc.Panels, true)
	require.Equal(t, []string{"sales", "all"}, layout.DataPanels)
	require.Empty(t, layout.ExportPanels)

	instance := func(value string) DashboardExportPanel {
		return DashboardExportPanel{
			ID:     "sales",
			Repeat: &DashboardRepeat{ID: "city", Value: &value},
		}
	}
	query := DashboardQuery{
		Values: map[string]json.RawMessage{"city": []byte(`["A","B"]`)},
		export: &DashboardExportRequest{
			Panels: []DashboardExportPanel{
				instance("B"),
				{ID: "all"},
				instance("A"),
			},
		},
	}
	sheets, err := dashboardSheets(t.Context(), time.UTC, doc, query, results)
	require.NoError(t, err)
	require.Len(t, sheets, 3)
	require.Equal(t, "Продажи · B", sheets[0].Name)
	require.Equal(t, [][]any{{"B"}}, sheets[0].Data.Rows)
	require.Len(t, sheets[1].Data.Rows, 3)
	require.Equal(t, [][]any{{"A"}}, sheets[2].Data.Rows)

	for _, selection := range [][]DashboardExportPanel{
		{instance("C")},
		{{ID: "sales"}},
		{instance("B"), instance("B")},
		{{ID: "note"}},
		{{ID: "all", Repeat: instance("B").Repeat}},
	} {
		query.export.Panels = selection
		_, err = dashboardSheets(t.Context(), time.UTC, doc, query, results)
		require.Error(t, err)
	}

	results["sales"] = DashboardPanelResult{Error: dashboardPanelError}
	query.export.Panels = []DashboardExportPanel{{ID: "all"}, instance("A")}
	sheets, err = dashboardSheets(t.Context(), time.UTC, doc, query, results)
	require.Error(t, err)
	require.Nil(t, sheets)
}

func TestDashboardExportScope(t *testing.T) {
	t.Parallel()

	one := []DashboardExportPanel{{ID: "a"}}
	for _, input := range []DashboardExportRequest{
		{Format: "csv", Panels: one},
		{Format: "xlsx", Panels: one},
		{Format: "html"},
		{Format: "png"},
		{Format: "png", Panels: one, Device: "phone"},
		{Format: "pdf"},
		{Format: "pdf", Tabs: []string{"a", "b"}, Theme: "light"},
	} {
		input.Version = 1
		require.NoError(t, input.validate())
	}

	for _, input := range []DashboardExportRequest{
		{Format: "csv"},
		{Format: "xlsx", Theme: "dark", Panels: one},
		{Format: "exe"},
		{Format: "html", Panels: one},
		{Format: "html", Device: "bad"},
		{Format: "html", Theme: "bad"},
		{Format: "pdf", Panels: one},
		{Format: "pdf", Tabs: []string{}},
		{Format: "pdf", Tabs: []string{"a", "a"}},
		{Format: "png", Tabs: []string{"a"}},
		{Format: "png", Panels: []DashboardExportPanel{}},
		{Format: "png", Panels: []DashboardExportPanel{{ID: "a"}, {ID: "b"}}},
	} {
		input.Version = 1
		require.Error(t, input.validate(), "%+v", input)
	}
}
