package store

import (
	"context"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"
)

// CheckRunReportAccess проверяет видимость отчёта, его состояние и связь с расписанием без блокировок.
func CheckRunReportAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	draft bool,
) (bool, error) {
	row, err := q.GetVisibleRunReport(ctx, sqlcgen.GetVisibleRunReportParams{
		ReportID:  run.ReportID,
		AccountID: run.AuthorID,
		Draft:     draft,
		SystemRun: run.Kind == string(models.RunKindCron) ||
			run.Kind == string(models.RunKindPublic),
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

func checkQueuedRunTarget(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	active, archived bool,
) error {
	if archived || !active && run.Kind != string(models.RunKindTest) {
		return models.ErrNotFound
	}

	if run.Kind != string(models.RunKindCron) {
		return nil
	}

	if run.CronID == nil || run.EventType == nil {
		return models.ErrNotFound
	}

	linked, err := q.CheckCronRunTarget(ctx, sqlcgen.CheckCronRunTargetParams{
		ReportID: run.ReportID, CronID: *run.CronID, EventType: *run.EventType,
	})
	if err != nil {
		return err
	}

	if !linked {
		return models.ErrNotFound
	}

	return nil
}
