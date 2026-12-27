package runqueue

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"prism/internal/artifact"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5"
)

const (
	leaseCheckInterval = time.Second

	// ShutdownCleanupTimeout оставляет время на запись итогов и закрытие соединения.
	ShutdownCleanupTimeout = 2 * dbTimeout
)

// Executor координирует единственного исполнителя очереди и планировщика.
type Executor struct {
	queue         *Queue
	connConfig    *pgx.ConnConfig
	grace         time.Duration
	log           *slog.Logger
	ready         atomic.Bool
	cancelClaims  context.CancelFunc
	cancelRuns    context.CancelFunc
	done          chan struct{}
	publicMu      sync.Mutex
	publicRuns    sync.WaitGroup
	runContext    context.Context
	artifacts     *artifact.Store
	startDelivery func(context.Context) error
	syncDelivery  func(context.Context)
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

// OwnsLease проверяет исполнителя для HTTP-запросов вне контекста очереди.
func (e *Executor) OwnsLease(ctx context.Context, q *sqlcgen.Queries) bool {
	if !e.Ready() {
		return false
	}

	return CheckLease(
		context.WithValue(ctx, leaseKey{}, e.runContext.Value(leaseKey{})),
		q,
	) == nil
}

// SetDeliveryStartup откладывает применение настроек до получения блокировки исполнителя.
// Сверка адресов задерживает только получение заданий, кабинет уже доступен.
func (e *Executor) SetDeliveryStartup(
	start func(context.Context) error,
	syncChats func(context.Context),
) {
	e.startDelivery = start
	e.syncDelivery = syncChats
}

// Start получает блокировку, восстанавливает журнал и запускает компоненты.
// При занятой блокировке приложение может обслуживать запросы без запуска отчётов.
func (e *Executor) Start(
	ctx context.Context,
	prepare PrepareHandler,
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

	if e.startDelivery != nil {
		if err = e.startDelivery(ctx); err != nil {
			e.closeLease(lease)

			return fmt.Errorf("start delivery: %w", err)
		}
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

	go e.supervise(claims, runs, lease, prepare, schedule)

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
	prepare PrepareHandler,
	schedule func(context.Context),
) {
	defer close(e.done)
	defer e.closeLease(lease)
	defer e.cancelClaims()
	defer e.cancelRuns()
	defer e.stopAdmission()

	var components sync.WaitGroup

	if prepare != nil {
		components.Go(
			func() {
				if e.syncDelivery != nil {
					e.syncDelivery(claims)
				}

				e.queue.Work(claims, runs, e.connConfig, prepare, e.log)
			},
		)
	}

	if schedule != nil {
		components.Go(func() { schedule(claims) })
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
