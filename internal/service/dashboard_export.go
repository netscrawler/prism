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

// DashboardExportRequest задаёт публикацию, фильтры и область выгрузки.
type DashboardExportRequest struct {
	Version int64                      `json:"version"`
	Format  string                     `json:"format"`
	Theme   string                     `json:"theme,omitempty"`
	Device  string                     `json:"device,omitempty"`
	Tabs    []string                   `json:"tabs,omitempty"`
	Panels  []DashboardExportPanel     `json:"panels,omitempty"`
	Values  map[string]json.RawMessage `json:"values,omitempty"`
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
	result, err := m.prepareExport(ctx, id, input, link)
	if err != nil {
		return nil, err
	}

	return result.file, nil
}

func (m *DashboardManager) prepareExport(
	ctx context.Context,
	id uuid.UUID,
	input DashboardExportRequest,
	link *dashboardLink,
) (*DashboardResult, error) {
	if err := input.validate(); err != nil {
		return nil, err
	}

	query := DashboardQuery{Values: input.Values, export: &input}
	for _, panel := range input.Panels {
		query.Panels = append(query.Panels, panel.ID)
	}

	return m.executeDashboard(ctx, id, query, false, link)
}

func (in *DashboardExportRequest) snapshot() bool {
	return in != nil &&
		(in.Format == "png" || in.Format == "pdf" || in.Format == "html")
}

func (in *DashboardExportRequest) validate() error {
	count := len(in.Panels)
	if in.Version < 1 || count > 100 || in.Panels != nil && count == 0 {
		return invalidExport()
	}

	switch layout.Format(in.Format) {
	case layout.FormatCSV, layout.FormatXLSX:
		if in.Device != "" || in.Theme != "" || in.Tabs != nil || count == 0 ||
			(in.Format == "csv" && count != 1) {
			return invalidExport()
		}

		return nil

	case layout.FormatPNG:
		if count > 1 || in.Tabs != nil {
			return invalidExport()
		}

	case layout.FormatPDF:
		if count > 0 || in.Tabs != nil && len(in.Tabs) == 0 {
			return invalidExport()
		}

		seen := make(map[string]bool)
		for _, id := range in.Tabs {
			if id == "" || seen[id] {
				return invalidExport()
			}

			seen[id] = true
		}

	case layout.FormatHTML:
		if count > 0 || in.Tabs != nil {
			return invalidExport()
		}

	default:
		return invalidExport()
	}

	in.Device = cmp.Or(in.Device, "desktop")
	in.Theme = cmp.Or(in.Theme, "dark")

	if (in.Device != "desktop" && in.Device != "tablet" && in.Device != "phone") ||
		(in.Theme != "dark" && in.Theme != "light") {
		return invalidExport()
	}

	return nil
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
	repeats := dashboardRepeats(doc)
	titles := make(map[string]string)

	for _, panel := range doc.Panels {
		titles[panel.ID] = panel.Title
	}

	// Все экземпляры используют один расчёт графов и одни варианты фильтров.
	selected := dashboardOptionResults(doc, results)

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

func dashboardOptionResults(
	doc dsl.Dashboard,
	results map[string]DashboardPanelResult,
) map[string]DashboardPanelResult {
	selected := make(map[string]DashboardPanelResult)
	for _, v := range doc.Variables {
		if v.Source != nil {
			key := optionTarget(v.ID)

			selected[key] = results[key]
		}
	}

	return selected
}
