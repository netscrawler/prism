package store

import (
	"context"

	"support_bot/internal/db/sqlcgen"
)

// CheckRunReportAccess проверяет видимость отчёта, его состояние и связь с расписанием без блокировок.
func CheckRunReportAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	privileged bool,
) (bool, error) {
	row, err := q.GetVisibleRunReport(ctx, sqlcgen.GetVisibleRunReportParams{
		ReportID: run.ReportID, AccountID: run.AuthorID, Privileged: privileged,
	})
	if err != nil {
		return false, translateNoRows(err)
	}

	return row.Active, checkQueuedRunTarget(
		ctx,
		q,
		run,
		row.Active,
		row.Archived,
	)
}
