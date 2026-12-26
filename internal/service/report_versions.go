package service

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListVersions возвращает метаданные версий отчёта с проверкой прав на описание.
func (r *ReportReader) ListVersions(
	ctx context.Context,
	id uuid.UUID,
	limit int32,
	offset int64,
) ([]sqlcgen.ListReportVersionsRow, int, error) {
	reportID := accessUUID(id)

	if _, err := checkReportPolicy(ctx, r.q, reportID, false); err != nil {
		return nil, 0, err
	}

	total, err := r.q.CountReportVersions(
		ctx,
		sqlcgen.CountReportVersionsParams{
			ReportID: reportID, Actor: accessActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, models.ErrNotFound
	}

	if err != nil {
		return nil, 0, fmt.Errorf("count report versions: %w", err)
	}

	rows, err := r.q.ListReportVersions(ctx, sqlcgen.ListReportVersionsParams{
		ReportID: reportID,
		Actor:    accessActor(ctx),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list report versions: %w", err)
	}

	return rows, int(total), nil
}

// Version возвращает снимок отчёта с проверкой прав на описание.
func (r *ReportReader) Version(
	ctx context.Context,
	id uuid.UUID,
	version int32,
) (sqlcgen.GetReportVersionRow, error) {
	if _, err := checkReportPolicy(
		ctx,
		r.q,
		accessUUID(id),
		false,
	); err != nil {
		return sqlcgen.GetReportVersionRow{}, err
	}

	return getReportVersion(
		ctx,
		r.q,
		accessUUID(id),
		version,
	)
}

func getReportVersion(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID pgtype.UUID,
	version int32,
) (sqlcgen.GetReportVersionRow, error) {
	row, err := q.GetReportVersion(ctx, sqlcgen.GetReportVersionParams{
		ReportID: reportID, Actor: accessActor(ctx), Version: version,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetReportVersionRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetReportVersionRow{}, fmt.Errorf(
			"get report version: %w",
			err,
		)
	}

	return row, nil
}
