package runqueue

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"support_bot/internal/artifact"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5"
)

const (
	leaseCheckInterval  = time.Second
	liveCleanupInterval = 10 * time.Minute

	// ShutdownCleanupTimeout оставляет время на запись итогов и закрытие соединения.
	ShutdownCleanupTimeout = 2 * dbTimeout
)

// Executor координирует единственного исполнителя очереди и планировщика.
type Executor struct {
	queue        *Queue
	connConfig   *pgx.ConnConfig
	grace        time.Duration
	log          *slog.Logger
	ready        atomic.Bool
	cancelClaims context.CancelFunc
	cancelRuns   context.CancelFunc
	done         chan struct{}
	publicMu     sync.Mutex
	publicRuns   sync.WaitGroup
	runContext   context.Context
	artifacts    *artifact.Store
}

type leaseKey struct{}

type runLease struct {
	pid  int64
	lost func()
}

// CheckLease проверяет владение блокировкой до начала работы или отправки.
func CheckLease(ctx context.Context, q *sqlcgen.Queries) error {
	lease, ok := ctx.Value(leaseKey{}).(runLease)
	if !ok {
		return nil
	}

	attempt, cancel := context.WithTimeout(ctx, dbTimeout)
	defer cancel()

	held, err := q.HoldsRunExecutor(attempt, lease.pid)
	if err == nil && held {
		return nil
	}

	if ctx.Err() == nil {
		lease.lost()
	}

	return ErrExecutorUnavailable
}

// NewExecutor создаёт координатор с выделенной сессией PostgreSQL.
func NewExecutor(
	queue *Queue,
	connConfig *pgx.ConnConfig,
	grace time.Duration,
	log *slog.Logger,
) *Executor {
	return &Executor{
		queue:      queue,
		connConfig: connConfig,
		grace:      grace,
		log:        log,
	}
}

// Ready показывает, что исполнитель удерживает блокировку и принимает работу.
func (e *Executor) Ready() bool { return e.ready.Load() }

// SetArtifactStorage configures retention and cleanup before starting the executor.
func (e *Executor) SetArtifactStorage(
	store *artifact.Store,
	retention time.Duration,
) {
	e.artifacts = store
	e.queue.artifactRetention = retention
}

// Start получает блокировку, восстанавливает журнал и запускает компоненты.
// При занятой блокировке приложение может обслуживать запросы без запуска отчётов.
func (e *Executor) Start(
	ctx context.Context,
	handle Handler,
	schedule func(context.Context),
) error {
	lease, err := pgx.ConnectConfig(ctx, e.connConfig)
	if err != nil {
		return fmt.Errorf("connect run executor: %w", err)
	}

	q := sqlcgen.New(lease)

	acquired, err := q.TryLockRunExecutor(ctx)
	if err != nil {
		e.closeLease(lease)

		return fmt.Errorf("lock run executor: %w", err)
	}

	if !acquired {
		e.closeLease(lease)
		e.log.Warn("run executor is owned by another instance")

		return nil
	}

	// Восстанавливаем журнал в той же сессии, которая держит блокировку.
	recovered, err := e.recoverRuns(ctx, lease)
	if err != nil {
		e.closeLease(lease)

		return fmt.Errorf("interrupt stale running runs: %w", err)
	}

	for _, run := range recovered {
		e.queue.publishSystemRun(ctx, run)
	}

	if e.artifacts != nil {
		if err := e.artifacts.ResetWorkdir(); err != nil {
			e.closeLease(lease)

			return err
		}

		if _, err := e.artifacts.Cleanup(ctx); err != nil {
			e.closeLease(lease)

			return fmt.Errorf("clean artifact storage on startup: %w", err)
		}

		if err := e.artifacts.CleanupDashboards(ctx); err != nil {
			e.closeLease(lease)

			return fmt.Errorf("clean dashboard storage on startup: %w", err)
		}
	}

	leaseState := runLease{
		pid: int64(lease.PgConn().PID()),
		lost: sync.OnceFunc(func() {
			e.log.Error("run executor lease lost")
			e.stopAdmission()
			e.cancelClaims()
			e.cancelRuns()
		}),
	}
	lifetime := context.WithValue(
		context.WithoutCancel(ctx),
		leaseKey{},
		leaseState,
	)
	claims, cancelClaims := context.WithCancel(lifetime)
	runs, cancelRuns := context.WithCancel(lifetime)

	e.cancelClaims, e.cancelRuns = cancelClaims, cancelRuns
	e.done = make(chan struct{})
	e.publicMu.Lock()

	e.runContext = runs
	e.ready.Store(true)
	e.publicMu.Unlock()

	go e.supervise(claims, runs, lease, handle, schedule)

	return nil
}

func (e *Executor) recoverRuns(
	ctx context.Context,
	lease *pgx.Conn,
) ([]sqlcgen.Run, error) {
	var rows []sqlcgen.Run

	err := db.ExecTx(ctx, lease, func(q *sqlcgen.Queries) error {
		if err := q.LockRunClaim(ctx); err != nil {
			return fmt.Errorf("wait for in-flight claims: %w", err)
		}

		var err error

		rows, err = q.InterruptStaleRunningRuns(ctx)
		if err != nil {
			return err
		}

		for _, row := range rows {
			if err := q.MarkPendingDeliveriesUnknown(ctx, row.ID); err != nil {
				return fmt.Errorf("recover pending deliveries: %w", err)
			}

			if expiryErr := e.queue.setArtifactExpiry(
				ctx,
				q,
				row.ID,
				row.FinishedAt.Time,
			); expiryErr != nil {
				return expiryErr
			}
		}

		return nil
	})

	return rows, err
}

// Stop прекращает приём и даёт начатым запускам время завершиться.
func (e *Executor) Stop(ctx context.Context) error {
	if e.done == nil {
		return nil
	}

	e.stopAdmission()
	e.cancelClaims()

	timer := time.NewTimer(e.grace)
	defer timer.Stop()

	select {
	case <-e.done:
		return nil
	case <-timer.C:
		e.cancelRuns()
	case <-ctx.Done():
		e.cancelRuns()

		return ctx.Err()
	}

	select {
	case <-e.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (e *Executor) supervise(
	claims, runs context.Context,
	lease *pgx.Conn,
	handle Handler,
	schedule func(context.Context),
) {
	defer close(e.done)
	defer e.closeLease(lease)
	defer e.cancelClaims()
	defer e.cancelRuns()
	defer e.stopAdmission()

	var components sync.WaitGroup

	if handle != nil {
		components.Go(
			func() { e.queue.Work(claims, runs, e.connConfig, handle, e.log) },
		)
	}

	if schedule != nil {
		components.Go(func() { schedule(claims) })
	}

	if handle != nil || e.artifacts != nil {
		components.Go(func() { e.cleanArtifacts(claims) })
	}

	finished, markFinished := context.WithCancel(context.WithoutCancel(runs))

	go func() {
		components.Wait()
		e.stopAdmission()
		e.publicRuns.Wait()
		markFinished()
	}()

	ticker := time.NewTicker(leaseCheckInterval)
	defer ticker.Stop()

	queries := sqlcgen.New(lease)

	for {
		select {
		case <-finished.Done():
			return
		case <-ticker.C:
			if CheckLease(finished, queries) != nil {
				<-finished.Done()

				return
			}
		}
	}
}

func (e *Executor) cleanArtifacts(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()

	live := time.NewTicker(liveCleanupInterval)
	defer live.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if e.artifacts != nil {
				if _, err := e.artifacts.Cleanup(
					ctx,
				); err != nil &&
					ctx.Err() == nil {
					e.log.Warn("artifact cleanup failed")
				}
			}

		case <-daily.C:
			if e.artifacts != nil {
				if err := e.artifacts.CleanupDashboards(
					ctx,
				); err != nil &&
					ctx.Err() == nil {
					e.log.Warn("dashboard cleanup failed")
				}
			}

		case <-live.C:
			if err := e.cleanLive(ctx); err != nil && ctx.Err() == nil {
				e.log.Warn("live dashboard cleanup failed")
			}
		}
	}
}

func (e *Executor) cleanLive(ctx context.Context) error {
	if e.artifacts == nil {
		return sqlcgen.New(e.queue.pool).DeleteExpiredLiveResults(ctx)
	}

	_, err := e.artifacts.CleanupLive(ctx)

	return err
}

func (e *Executor) stopAdmission() {
	e.publicMu.Lock()
	e.ready.Store(false)
	e.publicMu.Unlock()
}

func (e *Executor) closeLease(lease *pgx.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), dbTimeout)
	defer cancel()

	// Закрытие выделенной сессии освобождает session-level блокировку.
	if err := lease.Close(ctx); err != nil {
		e.log.Warn("close run executor lease")
	}
}
