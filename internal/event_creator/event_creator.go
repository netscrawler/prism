package eventcreator

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"support_bot/internal/models"
)

// EventProvider загружает связи расписаний с отчётами для преобразования событий.
type EventProvider interface {
	// LoadEvents загружает все связи расписаний с отчётами.
	LoadEvents(ctx context.Context) ([]models.ReportCronEvent, error)
	// LoadEventsByCronName загружает связи для указанного расписания.
	LoadEventsByCronName(
		ctx context.Context,
		name string,
	) ([]models.ReportCronEvent, error)
}

// EventCreator преобразует события расписаний в события запуска отчётов и кеширует связи.
type EventCreator struct {
	// mu защищает кеш связей расписаний.
	mu sync.RWMutex
	// cache хранит события отчётов по имени расписания.
	cache map[string][]models.Event
	// InC принимает события расписаний.
	InC chan models.Event
	// OutC передаёт обычные события генерации и удаления отчётов.
	OutC chan models.Event

	// log записывает ход преобразования событий и ошибки.
	log *slog.Logger
	// ep загружает связи расписаний с отчётами.
	ep EventProvider
}

// New создаёт преобразователь событий расписания с пустым кешем.
func New(
	input chan models.Event,
	out chan models.Event,
	log *slog.Logger,
	ep EventProvider,
) *EventCreator {
	l := log.With(slog.Any("module", "event_creator"))

	return &EventCreator{
		cache: make(map[string][]models.Event),
		InC:   input,
		OutC:  out,
		log:   l,
		ep:    ep,
		mu:    sync.RWMutex{},
	}
}

// Start заполняет кеш связей и запускает обработку входящих событий до отмены контекста.
func (e *EventCreator) Start(ctx context.Context) error {
	e.cleaner(ctx)

	err := e.heat(ctx)
	if err != nil {
		return err
	}

	go func() {
		for {
			select {
			case <-ctx.Done():
				e.log.InfoContext(ctx, "context cancelled")

				return

			case ev, ok := <-e.InC:
				if !ok {
					e.log.ErrorContext(ctx, "input chan closed")

					return
				}

				gCtx, cancel := context.WithTimeout(ctx, 15*time.Second)

				// Событие удаления передаётся напрямую, остальные раскрываются в отчёты расписания.
				switch ev.Type {
				case models.EventTypeGenReport:
					e.createGenReportEvent(gCtx, ev)
				case models.EventTypeDeleteSentReport:
					e.createDeleteSentReportEvent(gCtx, ev)

				default:
					e.createGenReportEvent(gCtx, ev)
				}

				cancel()
			}
		}
	}()

	return nil
}

// reLoad сбрасывает кеш связей расписаний с отчётами.
func (e *EventCreator) reLoad() {
	e.mu.Lock()
	clear(e.cache)
	e.mu.Unlock()
}

// createGenReportEvent отправляет событие генерации для каждого отчёта, связанного с расписанием.
func (e *EventCreator) createGenReportEvent(
	ctx context.Context,
	ev models.Event,
) {
	events, err := e.getByCronName(ctx, ev.Name)
	if err != nil {
		e.log.ErrorContext(ctx, "error load events", slog.Any("error", err))

		return
	}

	for _, en := range events {
		select {
		case <-ctx.Done():
			e.log.InfoContext(ctx, "context cancelled")

			return

		case e.OutC <- en:
			e.log.DebugContext(
				ctx,
				"sending report event",
				slog.Any("event", ev),
			)
		}
	}
}

// createDeleteSentReportEvent передаёт событие удаления отправленных отчётов в выходной канал.
func (e *EventCreator) createDeleteSentReportEvent(
	ctx context.Context,
	ev models.Event,
) {
	select {
	case <-ctx.Done():
		e.log.InfoContext(ctx, "context cancelled")

		return

	case e.OutC <- ev:
		e.log.DebugContext(ctx, "sending deleting event", slog.Any("event", ev))
	}
}

// getByCronName возвращает события отчётов по имени расписания из кеша или хранилища.
func (e *EventCreator) getByCronName(
	ctx context.Context,
	name string,
) ([]models.Event, error) {
	e.mu.RLock()

	if ev, ok := e.cache[name]; ok {
		e.mu.RUnlock()

		return ev, nil
	}

	e.mu.RUnlock()

	events, err := e.ep.LoadEventsByCronName(ctx, name)
	if err != nil {
		return nil, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	var names []models.Event

	for _, ev := range events {
		names = append(names, models.Event{
			Name: ev.Name,
			Type: models.EventTypeGenReport,
		})

		// Одно расписание может запускать несколько отчётов.
		events, ok := e.cache[ev.CronName]
		if !ok {
			e.cache[ev.CronName] = []models.Event{
				{Name: ev.Name, Type: models.EventTypeGenReport},
			}

			continue
		}

		e.cache[ev.CronName] = append(
			events,
			models.Event{Name: ev.Name, Type: models.EventTypeGenReport},
		)
	}

	return names, nil
}

// cleaner запускает периодическую очистку кеша связей расписаний.
func (e *EventCreator) cleaner(ctx context.Context) {
	tick := time.NewTicker(5 * time.Minute)

	go func() {
		defer tick.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				e.reLoad()
				e.log.DebugContext(ctx, "cache cleaned")
			}
		}
	}()
}

// heat загружает все связи расписаний с отчётами в кеш.
func (e *EventCreator) heat(ctx context.Context) error {
	e.log.DebugContext(ctx, "start loading events")

	events, err := e.ep.LoadEvents(ctx)
	if err != nil {
		e.log.ErrorContext(ctx, "error loading events", slog.Any("error", err))

		return fmt.Errorf("errorl loading events: (%w)", err)
	}

	e.log.DebugContext(
		ctx,
		"event loaded successfully, start save to cache",
		slog.Any("events_count", len(events)),
	)

	e.mu.Lock()

	for _, ev := range events {
		events, ok := e.cache[ev.CronName]
		if !ok {
			e.cache[ev.CronName] = []models.Event{
				{Name: ev.Name, Type: models.EventTypeGenReport},
			}

			continue
		}

		e.cache[ev.CronName] = append(
			events,
			models.Event{Name: ev.Name, Type: models.EventTypeGenReport},
		)
	}

	e.mu.Unlock()
	e.log.DebugContext(ctx, "successfully add events to cache")

	return nil
}
