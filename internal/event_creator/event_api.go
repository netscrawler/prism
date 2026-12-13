// Package eventcreator создаёт события для запуска и удаления отчётов.
package eventcreator

import (
	"context"

	"support_bot/internal/models"
)

// EventAPI отправляет запросы на генерацию и удаление отчётов в каналы событий.
type EventAPI struct {
	// OutC передаёт обычные события генерации и удаления отчётов.
	OutC chan models.Event
	// OutSpC передаёт события разовой генерации для получателя.
	OutSpC chan models.SpecialEventForLK
}

// NewEventAPI создаёт отправитель событий с обычным и специальным каналами.
func NewEventAPI(
	outC chan models.Event,
	outSpC chan models.SpecialEventForLK,
) *EventAPI {
	return &EventAPI{
		OutC:   outC,
		OutSpC: outSpC,
	}
}

// ProduceSpecialEvent отправляет событие разовой генерации отчёта для получателя и периода.
func (api *EventAPI) ProduceSpecialEvent(
	ctx context.Context,
	name string,
	recipient models.Recipient,
	period models.PeriodName,
) {
	api.produceSpecialEvent(ctx, name, recipient, false, period)
}

// ProduceTestEvent — то же, что ProduceSpecialEvent, но с признаком пробного запуска.
func (api *EventAPI) ProduceTestEvent(
	ctx context.Context,
	name string,
	recipient models.Recipient,
	period models.PeriodName,
) {
	api.produceSpecialEvent(ctx, name, recipient, true, period)
}

// ProduceGenEvent отправляет событие обычной генерации отчёта по имени.
func (api *EventAPI) ProduceGenEvent(ctx context.Context, name string) {
	ev := models.SpecialEventForLK{
		Event: models.Event{
			Name: name,
			Type: models.EventTypeGenReport,
		},
	}

	go func() {
		select {
		case <-ctx.Done():
			return
		case api.OutSpC <- ev:
		}
	}()
}

// ProduceDelEvent отправляет событие удаления ранее доставленных отчётов.
func (api *EventAPI) ProduceDelEvent(ctx context.Context, name string) {
	ev := models.Event{
		Name: name,
		Type: models.EventTypeDeleteSentReport,
	}

	go func() {
		select {
		case <-ctx.Done():
			return
		case api.OutC <- ev:
		}
	}()
}

// produceSpecialEvent отправляет специальное событие с признаком пробного запуска.
func (api *EventAPI) produceSpecialEvent(
	ctx context.Context,
	name string,
	recipient models.Recipient,
	test bool,
	period models.PeriodName,
) {
	ev := models.SpecialEventForLK{
		Event: models.Event{
			Name: name,
			Type: models.EventTypeGenReportForTG,
		},
		Recipient: recipient,
		Test:      test,
		Period:    period,
	}

	go func() {
		select {
		case <-ctx.Done():
			return
		case api.OutSpC <- ev:
		}
	}()
}
