package service

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ListVersions возвращает метаданные версий отчёта после проверки прав на маршруте.
func (r *ReportReader) ListVersions(
	ctx context.Context,
	id uuid.UUID,
	limit int32,
	offset int64,
) ([]sqlcgen.ListReportVersionsRow, int, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	total, err := r.q.CountReportVersions(ctx, reportID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, models.ErrNotFound
	}

	if err != nil {
		return nil, 0, fmt.Errorf("count report versions: %w", err)
	}

	rows, err := r.q.ListReportVersions(ctx, sqlcgen.ListReportVersionsParams{
		ReportID: reportID, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list report versions: %w", err)
	}

	return rows, int(total), nil
}

// Version возвращает снимок отчёта после проверки прав на маршруте.
func (r *ReportReader) Version(
	ctx context.Context,
	id uuid.UUID,
	version int32,
) (sqlcgen.GetReportVersionRow, error) {
	return getReportVersion(
		ctx,
		r.q,
		pgtype.UUID{Bytes: id, Valid: true},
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
		ReportID: reportID, Version: version,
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
