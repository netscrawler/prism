package runqueue

import (
	"context"
	"errors"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrRunTimeout означает, что выполнение прервано по дедлайну.
	ErrRunTimeout = errors.New("run timed out")
	// ErrPublicReportChanged требует загрузить свежую ревизию отчёта.
	ErrPublicReportChanged = errors.New("public report changed")
)

// Public исполняет синхронный публичный запрос в общей ёмкости очереди.
func (e *Executor) Public(
	ctx context.Context,
	token uuid.UUID,
	report models.Report,
	handle Handler,
) error {
	e.publicMu.Lock()

	if !e.Ready() {
		e.publicMu.Unlock()

		return ErrExecutorUnavailable
	}

	lifetime := e.runContext
	e.publicRuns.Add(1)
	e.publicMu.Unlock()

	defer e.publicRuns.Done()

	runCtx, cancel := context.WithCancel(
		context.WithValue(ctx, leaseKey{}, lifetime.Value(leaseKey{})),
	)
	defer cancel()

	stop := context.AfterFunc(lifetime, cancel)
	defer stop()

	run, err := e.startPublic(runCtx, token, report)
	if err != nil {
		return err
	}

	result, err := e.queue.execute(runCtx, run, handle, e.log)
	if err != nil {
		return err
	}

	if result.ErrorCode == codeRunTimeout {
		return ErrRunTimeout
	}

	if result.State == stateInterrupted || runCtx.Err() != nil {
		return ErrExecutorUnavailable
	}

	return nil
}

func (e *Executor) startPublic(
	ctx context.Context,
	token uuid.UUID,
	report models.Report,
) (sqlcgen.Run, error) {
	var run sqlcgen.Run

	err := db.ExecTx(ctx, e.queue.pool, func(q *sqlcgen.Queries) error {
		reportID := pgtype.UUID{Bytes: report.ID, Valid: true}

		revision, err := q.LockPublicRunReport(
			ctx,
			sqlcgen.LockPublicRunReportParams{
				PublicID: pgtype.UUID{
					Bytes: token,
					Valid: true,
				},
				ReportID: reportID,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrLinkExpired
		}

		if err != nil {
			return err
		}

		if revision != report.Revision {
			return ErrPublicReportChanged
		}

		if lockErr := q.LockRunEnqueue(ctx); lockErr != nil {
			return lockErr
		}

		if lockErr := q.LockRunClaim(ctx); lockErr != nil {
			return lockErr
		}

		if !e.Ready() {
			return ErrExecutorUnavailable
		}

		if leaseErr := CheckLease(ctx, q); leaseErr != nil {
			return leaseErr
		}

		now := time.Now()

		run, err = q.StartPublicRun(ctx, sqlcgen.StartPublicRunParams{
			ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
			ReportID:       reportID,
			ReportName:     &report.Name,
			ReportRevision: &report.Revision,
			StartedAt:      pgtype.Timestamptz{Time: now, Valid: true},
			DeadlineAt: pgtype.Timestamptz{
				Time:  now.Add(e.queue.runTimeout),
				Valid: true,
			},
			QueuedAfter: pgtype.Timestamptz{
				Time:  now.Add(-e.queue.queueTimeout),
				Valid: true,
			},
			Concurrency: int64(e.queue.concurrency),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrQueueFull
		}

		return err
	})

	return run, err
}
