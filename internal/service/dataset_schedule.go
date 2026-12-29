package service

import (
	"context"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunDatasetSchedules обрабатывает минуты со старта владельца очереди.
func (m *DatasetManager) RunDatasetSchedules(ctx context.Context) {
	runMinutes(ctx, m.runDatasetTick)
}

func runMinutes(ctx context.Context, run func(context.Context, time.Time)) {
	tick := time.Now().Truncate(time.Minute)
	for ctx.Err() == nil {
		tick = tick.Add(time.Minute)

		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(tick)):
			run(ctx, tick)
		}
	}
}

func (m *DatasetManager) runDatasetTick(ctx context.Context, tick time.Time) {
	stale, err := m.q.ClaimStaleDatasets(
		ctx,
		pgtype.Timestamptz{Time: tick, Valid: true},
	)
	if err != nil {
		m.log.ErrorContext(ctx, "cannot check dataset age")
	}

	for _, id := range stale {
		m.datasetEvent(ctx, id.Bytes, "stale")
	}

	rows, err := m.q.ListDatasetSchedules(ctx)
	if err != nil {
		m.log.ErrorContext(ctx, "cannot load dataset schedules")

		return
	}

	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}

		if err := m.refreshScheduled(ctx, row, tick); err != nil {
			m.log.ErrorContext(
				ctx,
				"scheduled dataset refresh failed",
				"dataset_id",
				uuid.UUID(row.ID.Bytes),
				"version",
				row.Version,
			)
		}
	}
}

func (m *DatasetManager) refreshScheduled(
	ctx context.Context,
	row sqlcgen.ListDatasetSchedulesRow,
	tick time.Time,
) error {
	previous := tick.Add(-time.Minute).In(m.snapshots.Location)
	schedule, err := models.ParseCron(row.Expression)

	if err != nil || !schedule.Next(previous).Equal(tick) {
		return err
	}

	n, err := m.q.ClaimDatasetRefresh(ctx, sqlcgen.ClaimDatasetRefreshParams{
		DatasetID: row.ID,
		OwnerID:   row.OwnerID,
		Version:   row.Version,
		Tick:      pgtype.Timestamptz{Time: tick, Valid: true},
	})
	if err != nil || n == 0 {
		return err
	}

	ctx = auth.WithPrincipal(ctx, auth.Principal{AccountID: row.OwnerID.Bytes})

	return m.refresh(ctx, row.ID.Bytes, int(row.Version))
}
