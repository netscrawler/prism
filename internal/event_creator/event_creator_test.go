package eventcreator

import (
	"context"
	"log/slog"
	"testing"

	"support_bot/internal/models"
)

// cronEventsFake подменяет источник связей расписаний в тестах.
type cronEventsFake struct {
	// calls считает вызовы тестового источника событий.
	calls int
}

// LoadEvents возвращает тестовые связи расписаний с отчётами.
func (*cronEventsFake) LoadEvents(
	context.Context,
) ([]models.ReportCronEvent, error) {
	return nil, nil
}

// LoadEventsByCronName возвращает тестовые связи для заданного расписания.
func (f *cronEventsFake) LoadEventsByCronName(
	context.Context,
	string,
) ([]models.ReportCronEvent, error) {
	f.calls++

	return []models.ReportCronEvent{{CronName: "morning", Name: "sales"}}, nil
}

// TestGetByCronNameCachesReportName проверяет кеширование имени отчёта по имени расписания.
func TestGetByCronNameCachesReportName(t *testing.T) {
	provider := &cronEventsFake{}
	creator := New(nil, nil, slog.Default(), provider)

	for range 2 {
		events, err := creator.getByCronName(t.Context(), "morning")
		if err != nil {
			t.Fatal(err)
		}

		if len(events) != 1 || events[0].Name != "sales" {
			t.Fatalf("got events %+v, want report sales", events)
		}
	}

	if provider.calls != 1 {
		t.Fatalf(
			"provider called %d times, want one cache miss",
			provider.calls,
		)
	}
}
