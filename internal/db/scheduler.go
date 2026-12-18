package db

import (
	"context"
	"fmt"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"
)

// BumpSchedulerRevision фиксирует желаемую ревизию и уведомление в транзакции изменения.
func BumpSchedulerRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
) (models.SchedulerStatus, error) {
	row, err := q.BumpSchedulerRevision(ctx)
	if err != nil {
		return models.SchedulerStatus{}, fmt.Errorf(
			"bump scheduler revision: %w",
			err,
		)
	}

	if err := q.NotifyScheduler(ctx); err != nil {
		return models.SchedulerStatus{}, fmt.Errorf("notify scheduler: %w", err)
	}

	return models.SchedulerStatus(row), nil
}
