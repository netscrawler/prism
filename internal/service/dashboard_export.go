package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/export/render/xlsx"

	"github.com/google/uuid"
)

// DashboardExportPanel выбирает панель или один экземпляр повтора.
type DashboardExportPanel struct {
	ID     string           `json:"id"`
	Repeat *DashboardRepeat `json:"repeat,omitempty"`
}

// DashboardExportRequest задаёт публикацию, фильтры и порядок листов.
type DashboardExportRequest struct {
	Version int64                      `json:"version"`
	Format  string                     `json:"format"`
	Panels  []DashboardExportPanel     `json:"panels"`
	Values  map[string]json.RawMessage `json:"values"`
}

func canExportDashboard(level string) bool {
	return level == string(sqlcgen.DashboardLevelExport) ||
		canWriteDashboard(level, dashboardDraftAction)
}

// Export выгружает данные опубликованного дашборда от имени зрителя.
func (m *DashboardManager) Export(
	ctx context.Context,
	id uuid.UUID,
	input DashboardExportRequest,
) ([]byte, error) {
	file, err := m.exportDashboard(ctx, id, input, nil)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return nil, m.AuditDenied(ctx, "dashboard.export")
	}

	return file, err
}

// ExportPublic применяет только разрешения ссылки, независимо от сессии.
func (m *DashboardManager) ExportPublic(
	ctx context.Context,
	token, password string,
	input DashboardExportRequest,
) ([]byte, error) {
	link, err := m.openLink(ctx, token, password)
	if err != nil {
		return nil, err
	}

	if !link.AllowExport {
		return nil, auth.ErrPermissionDenied
	}

	return m.exportDashboard(ctx, link.ID, input, link)
}

func (m *DashboardManager) exportDashboard(
	ctx context.Context,
	id uuid.UUID,
	input DashboardExportRequest,
	link *dashboardLink,
) ([]byte, error) {
	count := len(input.Panels)
	format := layout.Format(input.Format)

	if input.Version < 1 || count < 1 || count > 100 ||
		(format != layout.FormatCSV && format != layout.FormatXLSX) ||
		(format == layout.FormatCSV && count != 1) {
		return nil, invalidExport()
	}

	query := DashboardQuery{Values: input.Values, export: &input}
	for _, panel := range input.Panels {
		query.Panels = append(query.Panels, panel.ID)
	}

	result, err := m.executeDashboard(ctx, id, query, false, link)
	if err != nil {
		return nil, err
	}

	return result.file, nil
}

func invalidExport() error {
	return &auth.ValidationError{
		Field:   dashboardPanelsField,
		Code:    "invalid_export",
		Message: "Проверьте параметры выгрузки и доступность данных выбранных панелей.",
	}
}

func dashboardSheets(
	ctx context.Context,
	loc *time.Location,
	doc dsl.Dashboard,
	query DashboardQuery,
	results map[string]DashboardPanelResult,
) ([]xlsx.DataSheet, error) {
	repeats := make(map[string]string)
	titles := make(map[string]string)

	for _, panel := range doc.Panels {
		repeats[panel.ID] = panel.Repeat
		titles[panel.ID] = panel.Title
	}

	groups := func(items []dsl.DashboardItem) {
		for _, item := range items {
			if g := item.Group; g != nil && g.Repeat != "" {
				for _, id := range g.Panels {
					repeats[id] = g.Repeat
				}
			}
		}
	}
	groups(doc.Items)

	for _, tab := range doc.Tabs {
		groups(tab.Items)
	}

	// Все экземпляры используют один расчёт графов и одни варианты фильтров.
	selected := make(map[string]DashboardPanelResult)
	for _, v := range doc.Variables {
		if v.Source != nil {
			key := optionTarget(v.ID)

			selected[key] = results[key]
		}
	}

	var sheets []xlsx.DataSheet

	seen := make(map[[2]string]bool)

	for _, panel := range query.export.Panels {
		id := panel.ID
		name := cmp.Or(titles[id], id)

		key := [2]string{id, ""}

		query.Repeat = panel.Repeat

		if r := panel.Repeat; r != nil {
			if r.Value == nil || r.ID == "" || r.ID != repeats[id] {
				return nil, invalidDashboardRepeat()
			}

			key[1] = *r.Value

			name += " · " + *r.Value
		} else if repeats[id] != "" {
			return nil, invalidDashboardRepeat()
		}

		if seen[key] || results[id].Data == nil {
			return nil, invalidExport()
		}

		seen[key] = true

		selected[id] = results[id]

		result, err := dashboardSelection(ctx, loc, doc, query, selected)
		if err != nil {
			return nil, err
		}

		delete(selected, id)

		data := result.Panels[id].Data
		if data == nil {
			return nil, invalidExport()
		}

		sheets = append(sheets, xlsx.DataSheet{Name: name, Data: data})
	}

	return sheets, nil
}
