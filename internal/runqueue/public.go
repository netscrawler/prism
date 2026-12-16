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

// PublicAdmission повторно подтверждает публичный доступ в транзакции выделения слота.
type PublicAdmission func(context.Context, *sqlcgen.Queries) error

var (
	// ErrRunTimeout означает, что выполнение прервано по дедлайну.
	ErrRunTimeout = errors.New("run timed out")
	// ErrPublicReportChanged требует загрузить свежую ревизию отчёта.
	ErrPublicReportChanged = errors.New("public report changed")
)

// Public исполняет синхронный публичный запрос в общей ёмкости очереди.
func (e *Executor) Public(
	ctx context.Context,
	report models.Report,
	admit PublicAdmission,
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

	run, err := e.startPublic(runCtx, report, admit)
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
	report models.Report,
	admit PublicAdmission,
) (sqlcgen.Run, error) {
	var (
		run    sqlcgen.Run
		denied error
	)

	err := db.ExecTx(ctx, e.queue.pool, func(q *sqlcgen.Queries) error {
		reportID := pgtype.UUID{Bytes: report.ID, Valid: true}

		if err := admit(ctx, q); err != nil {
			if errors.Is(err, models.ErrLinkExpired) {
				// Проверка могла отозвать ссылку после потери прав автором.
				denied = err

				return nil
			}

			return err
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
		timeout := 5 * time.Minute

		if e.queue.runTimeout > 0 {
			timeout = min(timeout, e.queue.runTimeout)
		}

		var err error

		run, err = q.StartPublicRun(ctx, sqlcgen.StartPublicRunParams{
			ID:             pgtype.UUID{Bytes: uuid.New(), Valid: true},
			ReportID:       reportID,
			ReportName:     &report.Name,
			ReportRevision: &report.Revision,
			StartedAt:      pgtype.Timestamptz{Time: now, Valid: true},
			DeadlineAt: pgtype.Timestamptz{
				Time:  now.Add(timeout),
				Valid: true,
			},
			Concurrency: int64(e.queue.concurrency),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrQueueFull
		}

		return err
	})
	if err != nil {
		return sqlcgen.Run{}, err
	}

	return run, denied
}
