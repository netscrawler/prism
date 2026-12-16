package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var dashboardNodeID = regexp.MustCompile(dsl.NodeIDPattern)

// ListDashboardVersions возвращает версии узла всем, кто видит отчёт.
func (r *ReportReader) ListDashboardVersions(
	ctx context.Context,
	p auth.Principal,
	reportID uuid.UUID,
	nodeID string,
) ([]sqlcgen.ListDashboardVersionsRow, error) {
	if !dashboardNodeID.MatchString(nodeID) {
		return nil, models.ErrNotFound
	}

	if _, err := r.Get(ctx, p, reportID); err != nil {
		return nil, err
	}

	rows, err := r.q.ListDashboardVersions(
		ctx,
		sqlcgen.ListDashboardVersionsParams{
			ReportID: pgtype.UUID{Bytes: reportID, Valid: true},
			NodeID:   nodeID,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list dashboard versions: %w", err)
	}

	return rows, nil
}

// DashboardVersion возвращает метаданные файла после проверки доступа к отчёту.
func (r *ReportReader) DashboardVersion(
	ctx context.Context,
	p auth.Principal,
	reportID uuid.UUID,
	nodeID string,
	runID uuid.UUID,
) (sqlcgen.GetDashboardVersionRow, error) {
	if !dashboardNodeID.MatchString(nodeID) {
		return sqlcgen.GetDashboardVersionRow{}, models.ErrNotFound
	}

	if _, err := r.Get(ctx, p, reportID); err != nil {
		return sqlcgen.GetDashboardVersionRow{}, err
	}

	version, err := r.q.GetDashboardVersion(
		ctx,
		sqlcgen.GetDashboardVersionParams{
			ReportID: pgtype.UUID{Bytes: reportID, Valid: true},
			NodeID:   nodeID,
			RunID:    pgtype.UUID{Bytes: runID, Valid: true},
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetDashboardVersionRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetDashboardVersionRow{}, fmt.Errorf(
			"get dashboard version: %w",
			err,
		)
	}

	return version, nil
}
