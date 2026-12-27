package sheduler

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	"prism/internal/metrics"
	"prism/internal/models"

	"github.com/robfig/cron/v3"
)

const (
	reconcileInterval = 5 * time.Second
	reconcileTimeout  = 2 * time.Second
)

// SheduleLoader загружает расписания и обновляет состояние их применения.
type SheduleLoader interface {
	LoadActive(ctx context.Context) ([]models.SheduleUnit, error)
	LoadSchedulerRevision(ctx context.Context) (int64, time.Time, error)
	MarkSchedulerApplied(ctx context.Context, revision int64) (bool, error)
	MarkSchedulerError(ctx context.Context, revision int64, code string) error
	ListenScheduleChanges(ctx context.Context, changes chan<- struct{}) error
	ClaimScheduledTick(
		ctx context.Context,
		unit models.SheduleUnit,
		revision int64,
		scheduledAt time.Time,
	) ([]string, error)
}

// Sheduler применяет расписание и передаёт события запуска обработчику.
type Sheduler struct {
	cron            *cron.Cron
	location        *time.Location
	log             *slog.Logger
	loader          SheduleLoader
	events          chan<- models.Event
	api             <-chan SheduleAPIEvent
	appliedRevision int64
	ready           atomic.Bool
}

// NewSheduler создаёт планировщик с хранилищем расписаний и каналами событий.
func NewSheduler(
	loader SheduleLoader,
	log *slog.Logger,
	events chan<- models.Event,
	api <-chan SheduleAPIEvent,
	location *time.Location,
) *Sheduler {
	return &Sheduler{
		cron:     cron.New(cron.WithLocation(location)),
		location: location,
		log:      log.With(slog.String("module", "sheduler")),
		loader:   loader,
		events:   events,
		api:      api,
	}
}

// Ready показывает, что планировщик успешно собрал расписание из БД.
func (s *Sheduler) Ready() bool {
	return s.ready.Load()
}

// Run применяет расписание, сверяет изменения и обрабатывает команды до отмены контекста.
func (s *Sheduler) Run(ctx context.Context) {
	ticker := time.NewTicker(reconcileInterval)
	defer ticker.Stop()

	changes := make(chan struct{}, 1)
	listenerDone := make(chan struct{})

	go func() {
		defer close(listenerDone)

		s.listen(ctx, changes)
	}()

	defer func() {
		s.ready.Store(false)
		s.setRunning(false)
		<-listenerDone
	}()

	enabled := true
	commands := s.api
	s.reconcile(ctx, enabled)

	for {
		select {
		case <-ctx.Done():
			return
		case <-changes:
			s.reconcile(ctx, enabled)
		case <-ticker.C:
			s.reconcile(ctx, enabled)
		case command, ok := <-commands:
			if !ok {
				commands = nil

				continue
			}

			switch command {
			case eventStart:
				enabled = true
				s.reconcile(ctx, enabled)
				s.setRunning(s.Ready())

			case eventStop:
				enabled = false

				s.setRunning(false)

			default:
				s.log.DebugContext(ctx, "unknown scheduler command")
			}
		}
	}
}

func (s *Sheduler) listen(ctx context.Context, changes chan<- struct{}) {
	for ctx.Err() == nil {
		err := s.loader.ListenScheduleChanges(ctx, changes)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			s.log.WarnContext(ctx, "scheduler notifications unavailable")
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(reconcileInterval):
		}
	}
}

func (s *Sheduler) reconcile(ctx context.Context, enabled bool) {
	attempt, cancel := context.WithTimeout(ctx, reconcileTimeout)
	defer cancel()

	revision, updatedAt, err := s.loader.LoadSchedulerRevision(attempt)
	if err != nil {
		if ctx.Err() == nil {
			metrics.SchedulerApplyErrors.WithLabelValues("revision_unavailable").
				Inc()
			s.log.ErrorContext(ctx, "scheduler revision unavailable")
		}

		return
	}

	if s.Ready() && s.appliedRevision == revision {
		return
	}

	units, err := s.loader.LoadActive(attempt)
	if err != nil {
		s.recordError(ctx, revision, "load_failed")

		return
	}

	next := s.build(ctx, units, revision)
	if next == nil {
		s.recordError(ctx, revision, "invalid_cron")

		return
	}

	current, err := s.loader.MarkSchedulerApplied(attempt, revision)
	if err != nil {
		s.recordError(ctx, revision, "apply_failed")

		return
	}

	if !current {
		return
	}

	s.cron.Stop()

	s.cron = next
	s.appliedRevision = revision
	s.setRunning(enabled)
	metrics.SchedulerApplyDelay.Observe(max(0, time.Since(updatedAt).Seconds()))
	s.ready.Store(true)
}

func (s *Sheduler) build(
	ctx context.Context,
	units []models.SheduleUnit,
	revision int64,
) *cron.Cron {
	next := cron.New(cron.WithLocation(s.location))
	for _, unit := range units {
		schedule, err := models.ParseCron(unit.Crontab)
		if errors.Is(err, models.ErrImpossibleCronDate) {
			// Старые записи без возможных тиков не должны останавливать остальные расписания.
			continue
		}

		if err != nil {
			return nil
		}

		var id cron.EntryID

		id = next.Schedule(schedule, cron.FuncJob(func() {
			// Cron обновляет Prev до того, как обработает запрос Entry.
			s.tick(ctx, unit, revision, next.Entry(id).Prev)
		}))
	}

	return next
}

func (s *Sheduler) tick(
	ctx context.Context,
	unit models.SheduleUnit,
	revision int64,
	scheduledAt time.Time,
) {
	if ctx.Err() != nil || scheduledAt.IsZero() ||
		time.Since(scheduledAt) >= time.Minute {
		return
	}

	attempt, cancel := context.WithTimeout(ctx, reconcileTimeout)
	defer cancel()

	names, err := s.loader.ClaimScheduledTick(
		attempt,
		unit,
		revision,
		scheduledAt.UTC(),
	)
	if err != nil {
		s.log.ErrorContext(
			ctx,
			"cannot claim scheduled tick",
			slog.Any("error", err),
		)

		return
	}

	for _, name := range names {
		select {
		case <-ctx.Done():
			return
		case s.events <- models.NewEvent(name, unit.EventType):
		}
	}
}

func (s *Sheduler) recordError(
	ctx context.Context,
	revision int64,
	code string,
) {
	if ctx.Err() != nil {
		return
	}

	metrics.SchedulerApplyErrors.WithLabelValues(code).Inc()
	s.log.ErrorContext(ctx, "scheduler apply failed", slog.String("code", code))

	attempt, cancel := context.WithTimeout(ctx, reconcileTimeout)
	defer cancel()

	if err := s.loader.MarkSchedulerError(attempt, revision, code); err != nil {
		s.log.ErrorContext(ctx, "scheduler cannot record apply failure")
	}
}

func (s *Sheduler) setRunning(enabled bool) {
	if enabled {
		s.cron.Start()
		metrics.SchedulerRunning.Set(1)

		return
	}

	s.cron.Stop()
	metrics.SchedulerRunning.Set(0)
}
