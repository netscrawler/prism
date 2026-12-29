package service

import (
	"context"
	"errors"
	"time"

	"prism/internal/artifact"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func (m *DatasetManager) datasetEvent(
	ctx context.Context,
	id uuid.UUID,
	event string,
) {
	if m.notify == nil {
		return
	}

	if err := m.notify(ctx, id, event); err != nil {
		m.log.ErrorContext(
			ctx,
			"dataset alert failed",
			"dataset_id",
			id,
			"event",
			event,
		)
	}
}

// Завершение запроса или таймаут источника не отменяют запись итога.
func (m *DatasetManager) recordDataset(
	ctx context.Context,
	id uuid.UUID,
	version int,
	key string,
	start time.Time,
	cause error,
) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), m.timeout)
	defer cancel()

	run := sqlcgen.RecordDatasetRunParams{
		ID:        accessUUID(uuid.New()),
		DatasetID: accessUUID(id),
		Version:   int64(version),
		PlanKey:   key,
		StartedAt: pgtype.Timestamptz{
			Time:  start,
			Valid: true,
		},
		FinishedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
		State:      string(models.RunStatusSuccess),
	}
	timeout := errors.Is(cause, context.DeadlineExceeded)

	quota := errors.Is(cause, artifact.ErrStorageFull)
	if cause != nil {
		run.State = string(models.RunStatusFailed)
		switch {
		case timeout:
			run.ErrorCode = new("run_timeout")
		case quota:
			run.ErrorCode = new("storage_full")
		default:
			run.ErrorCode = new("dataset_failed")
		}
	}

	recovered, err := m.q.RecordDatasetRun(ctx, run)
	if err != nil {
		m.log.ErrorContext(ctx, "cannot record dataset run", "dataset_id", id)
	}

	if cause != nil {
		m.datasetEvent(ctx, id, "failed")
	}

	if timeout {
		m.datasetEvent(ctx, id, "timeout")
	}

	if quota {
		m.datasetEvent(ctx, id, "quota")
	}

	if recovered {
		m.datasetEvent(ctx, id, "recovered")
	}
}
