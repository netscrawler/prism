package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var dashboardNodeID = regexp.MustCompile(dsl.NodeIDPattern)

// LiveDashboard читает доступный HTML представления для учётки с доступом.
func (r *ReportReader) LiveDashboard(
	ctx context.Context,
	p auth.Principal,
	reportID uuid.UUID,
	nodeID string,
	resultID uuid.UUID,
	outputView bool,
) (sqlcgen.GetLiveDashboardRow, error) {
	if !dashboardNodeID.MatchString(nodeID) {
		return sqlcgen.GetLiveDashboardRow{}, models.ErrNotFound
	}

	if outputView {
		nodeID = outputViewPrefix + nodeID
	}

	result, err := r.q.GetLiveDashboard(ctx, sqlcgen.GetLiveDashboardParams{
		ReportID:  pgtype.UUID{Bytes: reportID, Valid: true},
		NodeID:    nodeID,
		ResultID:  pgtype.UUID{Bytes: resultID, Valid: true},
		AccountID: pgtype.UUID{Bytes: p.AccountID, Valid: true},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetLiveDashboardRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetLiveDashboardRow{}, fmt.Errorf(
			"get live dashboard: %w",
			err,
		)
	}

	return result, nil
}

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
			AccountID: pgtype.UUID{Bytes: p.AccountID, Valid: true},
			ReportID:  pgtype.UUID{Bytes: reportID, Valid: true},
			NodeID:    nodeID,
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
			AccountID: pgtype.UUID{Bytes: p.AccountID, Valid: true},
			ReportID:  pgtype.UUID{Bytes: reportID, Valid: true},
			NodeID:    nodeID,
			RunID:     pgtype.UUID{Bytes: runID, Valid: true},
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
