// Package cleanup запускает очистки и хранит результат последней попытки каждой.
package cleanup

import (
	"context"
	"log/slog"
	"maps"
	"sync"
	"time"
)

// Kind — безопасное имя очистки для диагностики и метрик.
type Kind string

// Виды фоновых очисток.
const (
	DraftConnections   Kind = "draft_connections"
	Artifacts          Kind = "artifacts"
	Dashboards         Kind = "dashboards"
	LiveResults        Kind = "live_results"
	Audit              Kind = "audit"
	Runs               Kind = "runs"
	IdempotencyKeys    Kind = "idempotency_keys"
	APITokens          Kind = "api_tokens"
	Sessions           Kind = "sessions"
	TelegramLinkCodes  Kind = "telegram_link_codes"
	TelegramLinkIssues Kind = "telegram_link_issues"
)

// Интервалы фоновых проходов.
const (
	LiveInterval = 10 * time.Minute
	Hourly       = time.Hour
	Daily        = 24 * time.Hour
)

// Task задаёт функцию очистки, её вид и интервал запуска.
type Task struct {
	Kind  Kind
	Every time.Duration
	Run   func(context.Context) error
}

// Result описывает завершённую попытку очистки.
type Result struct {
	FinishedAt time.Time `json:"finished_at"`
	ErrorCode  string    `json:"error_code,omitempty"`
}

// Scheduler выполняет очистки по очереди и сохраняет результаты в памяти.
type Scheduler struct {
	log     *slog.Logger
	tasks   []Task
	mu      sync.RWMutex
	results map[Kind]Result
}

// New регистрирует очистки. Владелец lease запускает Run после подготовки воркера.
func New(log *slog.Logger, tasks ...Task) *Scheduler {
	return &Scheduler{log: log, tasks: tasks, results: make(map[Kind]Result)}
}

// Snapshot возвращает копию результатов без внутренних ошибок.
func (s *Scheduler) Snapshot() map[Kind]Result {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return maps.Clone(s.results)
}

// Run выполняет начальную очистку и следующие проходы до отмены ctx.
func (s *Scheduler) Run(ctx context.Context) {
	hourly := time.NewTicker(Hourly)
	defer hourly.Stop()

	daily := time.NewTicker(Daily)
	defer daily.Stop()

	live := time.NewTicker(LiveInterval)
	defer live.Stop()

	s.runPass(ctx, Hourly)
	s.runPass(ctx, Daily)

	for {
		select {
		case <-ctx.Done():
			return
		case <-hourly.C:
			s.runPass(ctx, Hourly)
		case <-daily.C:
			s.runPass(ctx, Daily)
		case <-live.C:
			s.runPass(ctx, LiveInterval)
		}
	}
}

func (s *Scheduler) runPass(ctx context.Context, interval time.Duration) {
	for _, task := range s.tasks {
		if ctx.Err() != nil {
			return
		}

		if task.Every != interval {
			continue
		}

		err := task.Run(ctx)
		if ctx.Err() != nil {
			return
		}

		result := Result{FinishedAt: time.Now().UTC()}
		if err != nil {
			result.ErrorCode = "cleanup_failed"

			s.log.WarnContext(
				ctx,
				"cleanup failed",
				slog.String("kind", string(task.Kind)),
			)
		}

		s.mu.Lock()

		s.results[task.Kind] = result
		s.mu.Unlock()
	}
}
