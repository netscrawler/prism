// Package runqueue stores and claims report runs in PostgreSQL.
package runqueue

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"sync"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrExecutorUnavailable означает, что исполнитель не принимает работу.
	ErrExecutorUnavailable = errors.New("run executor is unavailable")
	// ErrQueueFull означает, что исчерпан лимит ожидающих запусков.
	ErrQueueFull = errors.New("run queue is full")
	// ErrBusy означает, что боевой запуск этого отчёта уже ожидает или выполняется.
	ErrBusy = errors.New("production run is in progress")
	// ErrAuthorBusy означает, что у автора уже есть незавершённый запуск отчёта.
	ErrAuthorBusy = errors.New("run is in progress for this author")
)

type queueDB interface {
	db.TxBeginner
	sqlcgen.DBTX
}

// Queue управляет приёмом и выбором долговечных запусков.
type Queue struct {
	pool              queueDB
	concurrency       int
	queueSize         int
	runTimeout        time.Duration
	queueTimeout      time.Duration
	artifactRetention time.Duration
	finishSeed        maphash.Seed
	finishLocks       [64]sync.Mutex
	systemRunFinished func(context.Context, models.Run)
	prepare           PrepareHandler
}

// New создаёт очередь с проверенными лимитами и таймаутами.
func New(
	pool queueDB,
	concurrency, queueSize int,
	runTimeout, queueTimeout time.Duration,
) *Queue {
	return &Queue{
		pool:         pool,
		concurrency:  concurrency,
		queueSize:    queueSize,
		runTimeout:   runTimeout,
		queueTimeout: queueTimeout,
		finishSeed:   maphash.MakeSeed(),
	}
}

// SetSystemRunReporter подключает публикацию системных итогов до запуска воркеров.
func (q *Queue) SetSystemRunReporter(finish func(context.Context, models.Run)) {
	q.systemRunFinished = finish
}

// SetRunPreparer подключает подготовку запуска в транзакции выбора до запуска воркеров.
func (q *Queue) SetRunPreparer(prepare PrepareHandler) {
	q.prepare = prepare
}

func (q *Queue) finishLock(reportID pgtype.UUID) *sync.Mutex {
	hash := maphash.Bytes(q.finishSeed, reportID.Bytes[:])

	return &q.finishLocks[hash%uint64(len(q.finishLocks))]
}

func isProduction(kind string) bool {
	return kind == string(models.RunKindCron) ||
		kind == string(models.RunKindManual)
}

func (q *Queue) publishSystemRun(ctx context.Context, row sqlcgen.Run) {
	if q.systemRunFinished == nil || !isProduction(row.Kind) {
		return
	}

	run := models.Run{
		ID:         uuid.UUID(row.ID.Bytes),
		ReportID:   uuid.UUID(row.ReportID.Bytes),
		Kind:       models.RunKind(row.Kind),
		Status:     models.RunStatus(row.State),
		CreatedAt:  row.CreatedAt.Time,
		StartedAt:  row.StartedAt.Time,
		FinishedAt: row.FinishedAt.Time,
	}
	if row.ReportName != nil {
		run.ReportName = *row.ReportName
	}

	if row.ErrorCode != nil {
		run.ErrorCode = *row.ErrorCode
	}

	if row.ErrorMessage != nil {
		run.Error = *row.ErrorMessage
	}

	q.systemRunFinished(ctx, run)
}

// Enqueue ставит запуск в очередь в транзакции вызывающего с Read Committed. ErrBusy и
// ErrQueueFull оставляют транзакцию пригодной для записи пропущенного тика.
func (q *Queue) Enqueue(
	ctx context.Context,
	tx *sqlcgen.Queries,
	run sqlcgen.Run,
) (uuid.UUID, error) {
	if err := tx.LockRunEnqueue(ctx); err != nil {
		return uuid.Nil, fmt.Errorf("lock run queue: %w", err)
	}

	if run.AuthorID.Valid {
		busy, err := tx.HasUnfinishedAuthorRun(
			ctx,
			sqlcgen.HasUnfinishedAuthorRunParams{
				AuthorID: run.AuthorID,
				ReportID: run.ReportID,
				Preview:  run.Kind == string(models.RunKindPreview),
			},
		)
		if err != nil {
			return uuid.Nil, fmt.Errorf("check unfinished author run: %w", err)
		}

		if busy {
			return uuid.Nil, ErrAuthorBusy
		}
	}

	pending, err := tx.CountQueuedRuns(ctx)
	if err != nil {
		return uuid.Nil, fmt.Errorf("count queued runs: %w", err)
	}

	if pending >= int64(q.queueSize) {
		return uuid.Nil, ErrQueueFull
	}

	return insertLocked(ctx, tx, run)
}

func insertLocked(
	ctx context.Context,
	tx *sqlcgen.Queries,
	run sqlcgen.Run,
) (uuid.UUID, error) {
	id := uuid.New()

	inserted, err := tx.EnqueueRun(ctx, sqlcgen.EnqueueRunParams{
		ID:             pgtype.UUID{Bytes: id, Valid: true},
		Kind:           run.Kind,
		ReportID:       run.ReportID,
		ReportName:     run.ReportName,
		ReportRevision: run.ReportRevision,
		AuthorID:       run.AuthorID,
		AuthorLogin:    run.AuthorLogin,
		CronID:         run.CronID,
		EventType:      run.EventType,
		ScheduledAt:    run.ScheduledAt,
		Snapshot:       run.Snapshot,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("enqueue run: %w", err)
	}

	if inserted == 0 {
		return uuid.Nil, ErrBusy
	}

	if err := tx.NotifyRunQueued(ctx); err != nil {
		return uuid.Nil, fmt.Errorf("notify run queued: %w", err)
	}

	return id, nil
}

// Claim начинает первый подходящий запуск и возвращает его после commit.
// Если подходящего запуска пока нет, возвращает pgx.ErrNoRows.
func (q *Queue) Claim(
	ctx context.Context,
	now func() time.Time,
) (sqlcgen.Run, error) {
	claimed, err := q.claim(ctx, now, nil)

	return claimed.row, err
}

type claimedRun struct {
	row        sqlcgen.Run
	prepared   Preparation
	finishedAt time.Time
}

func (q *Queue) claim(
	ctx context.Context,
	now func() time.Time,
	prepare PrepareHandler,
) (claimedRun, error) {
	var claimed claimedRun

	err := db.ExecTx(ctx, q.pool, func(tx *sqlcgen.Queries) error {
		// Без общей блокировки два выбора могут увидеть один свободный слот.
		if err := tx.LockRunClaim(ctx); err != nil {
			return fmt.Errorf("lock run claim: %w", err)
		}

		if err := CheckLease(ctx, tx); err != nil {
			return err
		}

		started := now()

		var err error

		claimed.row, err = tx.ClaimRun(ctx, sqlcgen.ClaimRunParams{
			RunningSince: pgtype.Timestamptz{Time: started, Valid: true},
			Deadline: pgtype.Timestamptz{
				Time:  started.Add(q.runTimeout),
				Valid: true,
			},
			QueuedAfter: pgtype.Timestamptz{
				Time:  started.Add(-q.queueTimeout),
				Valid: true,
			},
			Concurrency: int64(q.concurrency),
			ViewSlots:   int64(q.concurrency / 2),
		})
		if err != nil {
			return err
		}

		if prepare != nil {
			claimed.prepared = prepare(ctx, tx, claimed.row)
			if failure := claimed.prepared.Failure; failure != nil {
				claimed.finishedAt = now()

				return q.saveRunResult(
					ctx,
					tx,
					claimed.row,
					claimed.finishedAt,
					failure,
				)
			}
		}

		return nil
	})
	if err != nil {
		return claimedRun{}, err
	}

	return claimed, nil
}
