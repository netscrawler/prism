package runqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	pollInterval     = time.Second
	sweepInterval    = 10 * time.Second
	dbTimeout        = 2 * time.Second
	stateInterrupted = "interrupted"
	codeRunTimeout   = "run_timeout"
)

var (
	errRunNotRunning = errors.New("run is no longer running")
	errRunResult     = errors.New("invalid terminal run result")
)

// Handler исполняет захваченное задание до результата или отмены ctx.
type Handler func(ctx context.Context, run sqlcgen.Run) Result

// PrepareHandler подготавливает исполнение или терминальный итог в транзакции claim.
type PrepareHandler func(context.Context, *sqlcgen.Queries, sqlcgen.Run) Preparation

// Preparation задаёт обработчик принятого снимка или отказ до исполнения.
type Preparation struct {
	Handle  Handler
	Failure *Result
}

// Result содержит итог и безопасные метаданные для журнала запуска.
type Result struct {
	State        string
	ErrorCode    string
	ErrorMessage string
	SkipReason   string
	DataHash     string
	Nodes        []models.RunNodeTelemetry
	View         *ViewResult
	AfterCommit  func(context.Context, time.Time, Result)
}

// Work запускает пул воркеров и ждёт их остановки. Отмена claimCtx прекращает
// выбор новых заданий, отмена runCtx дополнительно прерывает исполняемые задания.
func (q *Queue) Work(
	claimCtx, runCtx context.Context,
	connConfig *pgx.ConnConfig,
	handle Handler,
	log *slog.Logger,
) {
	claims, cancel := context.WithCancel(claimCtx)
	defer cancel()

	stop := context.AfterFunc(runCtx, cancel)
	defer stop()

	wake := make(chan struct{}, q.concurrency)

	var workers sync.WaitGroup

	for range q.concurrency {
		workers.Go(func() {
			q.work(claims, runCtx, wake, handle, log)
		})
	}

	workers.Go(func() { q.sweep(claims, log) })

	if connConfig != nil {
		workers.Go(func() { listenRuns(claims, connConfig, wake, log) })
	}

	workers.Wait()
}

func (q *Queue) work(
	claimCtx, runCtx context.Context,
	wake <-chan struct{},
	handle Handler,
	log *slog.Logger,
) {
	poll := time.NewTicker(pollInterval)
	defer poll.Stop()

	for claimCtx.Err() == nil && runCtx.Err() == nil {
		claimed, err := q.claim(claimCtx, time.Now, q.prepare)
		if err == nil {
			if failure := claimed.prepared.Failure; failure != nil {
				if failure.AfterCommit != nil {
					failure.AfterCommit(runCtx, claimed.finishedAt, *failure)
				}

				continue
			}

			prepared := claimed.prepared.Handle
			if prepared == nil {
				prepared = handle
			}

			//nolint:errcheck,gosec // recordResult уже журналирует ошибки сохранения.
			_, _ = q.execute(runCtx, claimed.row, prepared, log)

			continue
		}

		if claimCtx.Err() == nil && !errors.Is(err, pgx.ErrNoRows) {
			log.ErrorContext(claimCtx, "claim run failed")
		}

		select {
		case <-claimCtx.Done():
			return
		case <-poll.C:
		case <-wake:
		}
	}
}

func (q *Queue) execute(
	runCtx context.Context,
	run sqlcgen.Run,
	handle Handler,
	log *slog.Logger,
) (Result, error) {
	ctx, cancel := context.WithDeadline(runCtx, run.DeadlineAt.Time)
	defer cancel()

	queries := sqlcgen.New(q.pool)
	if run.Kind == string(models.RunKindView) {
		viewCtx, stopView := viewContext(ctx, queries, run.ID)
		defer stopView()

		ctx = viewCtx
	}

	var (
		result   Result
		leaseErr error
	)

	if ctx.Err() == nil {
		leaseErr = CheckLease(ctx, queries)
		if leaseErr == nil {
			result = handle(ctx, run)
			if ctx.Err() == nil {
				leaseErr = CheckLease(ctx, queries)
			}
		}
	}

	finished := time.Now()
	notifications, nodes := result.AfterCommit, result.Nodes

	switch {
	case !finished.Before(run.DeadlineAt.Time),
		errors.Is(ctx.Err(), context.DeadlineExceeded) && runCtx.Err() == nil:
		result = Result{
			State: stateInterrupted, ErrorCode: codeRunTimeout,
			ErrorMessage: "Превышено время исполнения запуска.",
		}

	case ctx.Err() != nil, leaseErr != nil:
		result = processInterrupted()
	case !result.valid():
		result = Result{
			State: "failed", ErrorCode: "invalid_run_result",
			ErrorMessage: "Исполнитель вернул недопустимый итог запуска.",
		}
	}

	result.AfterCommit, result.Nodes = notifications, nodes

	err := q.recordResult(runCtx, run, finished, &result, log)

	return result, err
}

func (q *Queue) recordResult(
	ctx context.Context,
	run sqlcgen.Run,
	finished time.Time,
	result *Result,
	log *slog.Logger,
) error {
	if isProduction(run.Kind) {
		// Commit освобождает отчёт для следующего запуска до обработки алертов.
		lock := q.finishLock(run.ReportID)

		lock.Lock()
		defer lock.Unlock()
	}

	for {
		writeParent := ctx
		stopping := ctx.Err() != nil

		if stopping {
			writeParent = context.WithoutCancel(ctx)

			if result.State != stateInterrupted ||
				result.ErrorCode != codeRunTimeout {
				notifications, nodes := result.AfterCommit, result.Nodes

				*result = processInterrupted()
				result.AfterCommit, result.Nodes = notifications, nodes
			}
		}

		writeCtx, cancel := context.WithTimeout(writeParent, dbTimeout)
		err := q.finish(writeCtx, run, finished, result)

		cancel()

		if err == nil {
			if result.AfterCommit != nil {
				result.AfterCommit(ctx, finished, *result)
			}

			return nil
		}

		if errors.Is(err, errRunNotRunning) {
			return err
		}

		log.ErrorContext(
			ctx,
			"persist run result failed",
			slog.String("run_id", run.ID.String()),
		)

		if stopping {
			return err
		}

		select {
		case <-ctx.Done():
		case <-time.After(pollInterval):
		}
	}
}

func processInterrupted() Result {
	return Result{
		State: stateInterrupted, ErrorCode: "process_interrupted",
		ErrorMessage: "Исполнение прервано остановкой процесса.",
	}
}

func (r Result) valid() bool {
	switch r.State {
	case "succeeded":
		return true
	case "skipped":
		return r.SkipReason != ""
	case "failed", "partial", "interrupted", "cancelled":
		return r.ErrorCode != "" && r.ErrorMessage != ""
	default:
		return false
	}
}

func (q *Queue) finish(
	ctx context.Context,
	run sqlcgen.Run,
	finished time.Time,
	result *Result,
) error {
	return db.ExecTx(ctx, q.pool, func(tx *sqlcgen.Queries) error {
		return q.saveRunResult(ctx, tx, run, finished, result)
	})
}

func (q *Queue) saveRunResult(
	ctx context.Context,
	tx *sqlcgen.Queries,
	run sqlcgen.Run,
	finished time.Time,
	result *Result,
) error {
	id := run.ID
	if run.Kind == string(models.RunKindView) {
		if cancelErr := applyViewCancellation(
			ctx,
			tx,
			id,
			result,
		); cancelErr != nil {
			return cancelErr
		}
	}

	if !result.valid() {
		return errRunResult
	}

	var dedupReport pgtype.UUID

	if result.State == string(models.RunStatusSuccess) &&
		result.DataHash != "" {
		// Жизненный цикл отчёта берёт блокировку отчёта раньше блокировки запуска.
		var err error

		dedupReport, err = tx.LockRunDedupReport(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock dedup report: %w", err)
		}
	}

	count, err := tx.FinishRunningRun(ctx, sqlcgen.FinishRunningRunParams{
		ID:         id,
		State:      result.State,
		FinishedAt: pgtype.Timestamptz{Time: finished, Valid: true},
		ErrorCode:  result.ErrorCode,
		ErrorMessage: secret.Redact(
			strings.ReplaceAll(
				strings.ToValidUTF8(result.ErrorMessage, "�"),
				"\x00",
				"",
			),
		),
		SkipReason: result.SkipReason,
		DataHash:   result.DataHash,
	})
	if err != nil {
		return fmt.Errorf("finish run: %w", err)
	}

	if count == 0 {
		return errRunNotRunning
	}

	if result.View != nil &&
		(result.State == string(models.RunStatusSuccess) ||
			(result.State == string(models.RunStatusSkipped) && result.SkipReason == models.RunReasonEvaluate)) {
		if publishErr := publishViewResult(
			ctx,
			tx,
			id,
			finished,
			*result.View,
		); publishErr != nil {
			return publishErr
		}
	}

	if result.State == stateInterrupted {
		if updateErr := tx.MarkPendingDeliveriesUnknown(
			ctx,
			id,
		); updateErr != nil {
			return fmt.Errorf("interrupt pending deliveries: %w", updateErr)
		}
	}

	if expiryErr := q.setArtifactExpiry(
		ctx,
		tx,
		id,
		finished,
	); expiryErr != nil {
		return expiryErr
	}

	if dedupReport.Valid {
		if saveErr := tx.SaveRunDedupHash(ctx, sqlcgen.SaveRunDedupHashParams{
			ReportID: dedupReport, Hash: result.DataHash,
			UpdatedAt: pgtype.Timestamptz{Time: finished, Valid: true},
		}); saveErr != nil {
			return fmt.Errorf("save run dedup hash: %w", saveErr)
		}
	}

	if len(result.Nodes) == 0 {
		return nil
	}

	nodes, err := json.Marshal(result.Nodes)
	if err != nil {
		return fmt.Errorf("marshal run telemetry: %w", err)
	}

	return tx.InsertRunNodeTelemetry(
		ctx,
		sqlcgen.InsertRunNodeTelemetryParams{
			RunID: id, Nodes: nodes,
		},
	)
}

func (q *Queue) setArtifactExpiry(
	ctx context.Context,
	tx *sqlcgen.Queries,
	id pgtype.UUID,
	finished time.Time,
) error {
	if q.artifactRetention == 0 {
		return nil
	}

	err := tx.SetRunArtifactExpiry(ctx, sqlcgen.SetRunArtifactExpiryParams{
		RunID: id,
		ExpiresAt: pgtype.Timestamptz{
			Time: finished.Add(q.artifactRetention), Valid: true,
		},
		PreviewExpiresAt: pgtype.Timestamptz{
			Time: finished.Add(PreviewRetention), Valid: true,
		},
	})
	if err != nil {
		return fmt.Errorf("set artifact expiry: %w", err)
	}

	return nil
}

func (q *Queue) sweep(ctx context.Context, log *slog.Logger) {
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := q.expire(
				ctx,
				time.Now(),
			); err != nil &&
				ctx.Err() == nil {
				log.ErrorContext(ctx, "expire queued runs failed")
			}
		}
	}
}

func (q *Queue) expire(ctx context.Context, now time.Time) error {
	var expired []sqlcgen.ListExpiredQueuedRunsRow

	readCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	err := db.ExecTx(readCtx, q.pool, func(tx *sqlcgen.Queries) error {
		var queryErr error

		expired, queryErr = tx.ListExpiredQueuedRuns(
			readCtx,
			pgtype.Timestamptz{
				Time: now.Add(-q.queueTimeout), Valid: true,
			},
		)

		return queryErr
	})

	cancel()

	if err != nil {
		return err
	}

	for _, row := range expired {
		if err := q.expireRun(ctx, row, now); err != nil {
			return err
		}
	}

	return nil
}

func (q *Queue) expireRun(
	ctx context.Context,
	row sqlcgen.ListExpiredQueuedRunsRow,
	now time.Time,
) error {
	if isProduction(row.Kind) {
		lock := q.finishLock(row.ReportID)

		lock.Lock()
		defer lock.Unlock()
	}

	var finished sqlcgen.Run

	writeCtx, cancel := context.WithTimeout(ctx, dbTimeout)
	err := db.ExecTx(writeCtx, q.pool, func(tx *sqlcgen.Queries) error {
		var queryErr error

		finished, queryErr = tx.ExpireQueuedRun(
			writeCtx,
			sqlcgen.ExpireQueuedRunParams{
				ID:         row.ID,
				FinishedAt: pgtype.Timestamptz{Time: now, Valid: true},
			},
		)

		return queryErr
	})

	cancel()

	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}

	if err == nil {
		q.publishSystemRun(ctx, finished)
	}

	return err
}
