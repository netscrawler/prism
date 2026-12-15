package store

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/cases"
)

// InsertReport резервирует имя и сохраняет исходную версию в транзакции вызывающего.
func InsertReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	input sqlcgen.CreateReportDSLParams,
	comment *string,
) (pgtype.UUID, error) {
	reserved, err := q.ReserveReportName(ctx, cases.Fold().String(input.Name))
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("reserve report name: %w", err)
	}

	if reserved == 0 {
		return pgtype.UUID{}, models.ErrAlreadyExist
	}

	id, err := q.CreateReportDSL(ctx, input)
	if errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, models.ErrAlreadyExist
	}

	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("insert report: %w", err)
	}

	if err := q.AppendReportVersion(ctx, sqlcgen.AppendReportVersionParams{
		ReportID: id, Comment: comment,
	}); err != nil {
		return pgtype.UUID{}, fmt.Errorf(
			"insert initial report version: %w",
			err,
		)
	}

	return id, nil
}
