package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/export/render/csv"
	"prism/internal/export/render/xlsx"
	"prism/internal/export/snapshot"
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

func (m *DashboardManager) renderSnapshot(
	ctx context.Context,
	name string,
	doc dsl.Dashboard,
	query DashboardQuery,
	results map[string]DashboardPanelResult,
) (*DashboardResult, error) {
	view, err := query.snapshotResult(
		ctx,
		m.datasets.snapshots.Location,
		doc,
		results,
	)
	if err != nil {
		return nil, err
	}

	view.Name = name

	data, err := json.Marshal(view)
	if err != nil {
		return nil, invalidExport()
	}

	in := query.export

	file, err := snapshot.Render(
		ctx,
		m.browser,
		in.Format,
		in.Theme,
		in.Device,
		data,
	)
	if errors.Is(err, snapshot.ErrTooLarge) {
		return nil, &auth.ValidationError{
			Field:   "format",
			Code:    "snapshot_too_large",
			Message: "Снимок не помещается целиком. Уточните фильтры или выберите меньшую область.",
		}
	}

	if err != nil {
		return nil, err
	}

	return &DashboardResult{file: file}, nil
}

// После проверки доступа не повторяем долгую печать, если истёк last_success.
func checkedSnapshot(
	result *DashboardResult,
	err error,
	expires map[string]time.Time,
	check func(*sqlcgen.Queries) error,
) (*DashboardResult, error) {
	if err != nil {
		return nil, err
	}

	if expired := checkSnapshotExpiry(expires); expired != nil {
		return nil, expired
	}

	result.recheck = func(q *sqlcgen.Queries) error {
		if err := check(q); err != nil {
			return err
		}

		return checkSnapshotExpiry(expires)
	}

	return result, nil
}

func checkSnapshotExpiry(expires map[string]time.Time) error {
	now := time.Now()
	for _, until := range expires {
		if !now.Before(until) {
			return invalidExport()
		}
	}

	return nil
}
