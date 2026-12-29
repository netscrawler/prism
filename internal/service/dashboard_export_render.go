package service

import (
	"context"
	"time"

	"prism/internal/export/layout"
	"prism/internal/export/render/csv"
	"prism/internal/export/render/xlsx"
)

func renderDashboardExport(
	ctx context.Context,
	format string,
	sheets []xlsx.DataSheet,
	loc *time.Location,
) ([]byte, error) {
	if format == string(layout.FormatCSV) {
		return csv.RenderData(ctx, sheets[0].Data, loc)
	}

	return xlsx.RenderData(ctx, sheets, loc)
}
