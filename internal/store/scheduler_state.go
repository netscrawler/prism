package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// LoadSchedulerRevision возвращает желаемую ревизию и время её записи.
func (s *CronStore) LoadSchedulerRevision(
	ctx context.Context,
) (int64, time.Time, error) {
	row, err := s.q.GetSchedulerState(ctx)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("load scheduler revision: %w", err)
	}

	return row.DesiredRevision, row.UpdatedAt.Time, nil
}

// ClaimScheduledTick фиксирует запуск в очереди и возвращает только события очистки.
func (s *CronStore) ClaimScheduledTick(
	ctx context.Context,
	unit models.SheduleUnit,
	revision int64,
	scheduledAt time.Time,
) ([]string, error) {
	eventType, err := checkedInt32(unit.EventType)
	if err != nil {
		return nil, fmt.Errorf("invalid scheduled event type: %w", err)
	}

	cleanup := unit.EventType == int(models.EventTypeDeleteSentReport)

	var names []string

	err = db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		// Порядок блокировок совпадает с записью отчёта: отчёт, крон, ревизия планировщика.
		if !cleanup {
			if _, lockErr := q.LockScheduledReports(
				ctx,
				sqlcgen.LockScheduledReportsParams{
					CronName: unit.Name, EventType: eventType,
				},
			); lockErr != nil {
				return lockErr
			}
		}

		_, lockErr := q.LockScheduledCron(ctx, sqlcgen.LockScheduledCronParams{
			CronName: unit.Name, EventType: eventType,
		})
		if errors.Is(lockErr, pgx.ErrNoRows) {
			return nil
		}

		if lockErr != nil {
			return lockErr
		}

		targets, claimErr := q.ClaimScheduledTick(
			ctx,
			sqlcgen.ClaimScheduledTickParams{
				CronName:    unit.Name,
				Revision:    revision,
				EventType:   eventType,
				Cleanup:     cleanup,
				ScheduledAt: pgtype.Timestamptz{Time: scheduledAt, Valid: true},
			},
		)
		if claimErr != nil {
			return claimErr
		}

		for _, target := range targets {
			if cleanup {
				names = append(names, target.Name)

				continue
			}

			if enqueueErr := s.enqueueCron(ctx, q, target); enqueueErr != nil {
				return enqueueErr
			}
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("claim scheduled tick: %w", err)
	}

	return names, nil
}

func (s *CronStore) enqueueCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	target sqlcgen.ClaimScheduledTickRow,
) error {
	row, err := q.GetReportRowByID(ctx, target.ReportID)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !row.Active {
		return nil
	}

	if err != nil {
		return err
	}

	raw, err := s.snapshots.Build(ctx, q, row, RunSnapshotOptions{
		Channel: "cron", Base: target.ScheduledAt.Time,
	})
	if err == nil {
		_, err = s.queue.Enqueue(ctx, q, sqlcgen.Run{
			Kind:           "cron",
			ReportID:       target.ReportID,
			ReportName:     &row.Name,
			ReportRevision: &row.Revision,
			CronID:         &target.CronID,
			EventType:      &target.EventType,
			ScheduledAt:    target.ScheduledAt,
			Snapshot:       raw,
		})
	}

	var reason string

	switch {
	case errors.Is(err, models.ErrNotFound):
		reason = "source_unavailable"
	case errors.Is(err, runqueue.ErrBusy):
		reason = "busy"
	case errors.Is(err, runqueue.ErrQueueFull):
		reason = "queue_full"
	default:
		return err
	}

	return q.InsertSkippedCronRun(ctx, sqlcgen.InsertSkippedCronRunParams{
		ID: pgtype.UUID{
			Bytes: uuid.New(),
			Valid: true,
		},
		ReportID:       target.ReportID,
		ReportName:     &target.Name,
		ReportRevision: target.Revision,
		CronID:         &target.CronID,
		EventType:      &target.EventType,
		ScheduledAt:    target.ScheduledAt,
		SkipReason:     &reason,
	})
}

// MarkSchedulerApplied подтверждает ревизию, пока она ещё желаемая.
func (s *CronStore) MarkSchedulerApplied(
	ctx context.Context,
	revision int64,
) (bool, error) {
	rows, err := s.q.MarkSchedulerApplied(ctx, revision)
	if err != nil {
		return false, fmt.Errorf("record applied schedule: %w", err)
	}

	return rows != 0, nil
}

// MarkSchedulerError записывает устойчивый код ошибки для текущей желаемой ревизии.
func (s *CronStore) MarkSchedulerError(
	ctx context.Context,
	revision int64,
	code string,
) error {
	err := s.q.MarkSchedulerError(ctx, sqlcgen.MarkSchedulerErrorParams{
		DesiredRevision: revision,
		ErrorCode:       &code,
	})
	if err != nil {
		return fmt.Errorf("record scheduler error: %w", err)
	}

	return nil
}

// ListenScheduleChanges передаёт сигналы после подписки и после каждого уведомления.
func (s *CronStore) ListenScheduleChanges(
	ctx context.Context,
	changes chan<- struct{},
) (resultErr error) {
	setupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	// LISTEN не занимает слот рабочего пула, даже если max_conns = 1.
	conn, err := pgx.ConnectConfig(setupCtx, s.pool.Config().ConnConfig)
	if err != nil {
		return fmt.Errorf("connect scheduler listener: %w", err)
	}

	defer func() {
		closeCtx, closeCancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			2*time.Second,
		)
		defer closeCancel()

		if closeErr := conn.Close(closeCtx); closeErr != nil {
			resultErr = errors.Join(
				resultErr,
				fmt.Errorf("close scheduler listener: %w", closeErr),
			)
		}
	}()

	if _, err := conn.Exec(setupCtx, "listen scheduler"); err != nil {
		return fmt.Errorf("listen for scheduler changes: %w", err)
	}

	cancel()

	for {
		select {
		case changes <- struct{}{}:
		default:
		}

		if _, err := conn.WaitForNotification(ctx); err != nil {
			return fmt.Errorf("wait for scheduler change: %w", err)
		}
	}
}
