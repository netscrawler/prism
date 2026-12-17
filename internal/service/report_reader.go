package service

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ReportReader читает отчёты для личного кабинета с учётом видимости.
type ReportReader struct {
	q *sqlcgen.Queries
}

// NewReportReader создаёт сервис чтения отчётов.
func NewReportReader(db sqlcgen.DBTX) *ReportReader {
	return &ReportReader{q: sqlcgen.New(db)}
}

// ReportListFilter задаёт фильтры и страницу списка отчётов.
type ReportListFilter struct {
	Q        string
	Active   *bool
	Archived bool
	GroupID  *uuid.UUID
	Limit    int32
	Offset   int64
}

// List возвращает страницу видимых отчётов и число строк по тем же фильтрам.
func (r *ReportReader) List(
	ctx context.Context,
	p auth.Principal,
	filter ReportListFilter,
) ([]sqlcgen.ListReportsRow, int, error) {
	query := sqlcgen.CountReportsParams{
		Privileged: auth.IsEditorOrAdmin(p),
		AccountID:  pgtype.UUID{Bytes: p.AccountID, Valid: true},
		Archived:   filter.Archived,
		Active:     filter.Active,
		Q:          filter.Q,
	}
	if filter.GroupID != nil {
		query.GroupID = pgtype.UUID{Bytes: *filter.GroupID, Valid: true}
	}

	total, err := r.q.CountReports(ctx, query)
	if err != nil {
		return nil, 0, fmt.Errorf("count reports: %w", err)
	}

	rows, err := r.q.ListReports(ctx, sqlcgen.ListReportsParams{
		Privileged: query.Privileged,
		AccountID:  query.AccountID,
		Archived:   query.Archived,
		Active:     query.Active,
		GroupID:    query.GroupID,
		Q:          query.Q,
		Limit:      filter.Limit,
		Offset:     filter.Offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list reports: %w", err)
	}

	return rows, int(total), nil
}

// Get возвращает отчёт, доступный указанной учётке, по его ID.
func (r *ReportReader) Get(
	ctx context.Context,
	p auth.Principal,
	id uuid.UUID,
) (sqlcgen.GetReportRow, error) {
	privileged := auth.IsEditorOrAdmin(p)
	row, err := r.q.GetReport(ctx, sqlcgen.GetReportParams{
		AccountID:  pgtype.UUID{Bytes: p.AccountID, Valid: true},
		Privileged: privileged,
		ID:         pgtype.UUID{Bytes: id, Valid: true},
	})

	if errors.Is(err, pgx.ErrNoRows) {
		return sqlcgen.GetReportRow{}, models.ErrNotFound
	}

	if err != nil {
		return sqlcgen.GetReportRow{}, fmt.Errorf("get report: %w", err)
	}

	if privileged || p.Role == auth.RoleViewer && row.ViewerVisible {
		return row, nil
	}

	return sqlcgen.GetReportRow{}, models.ErrNotFound
}
