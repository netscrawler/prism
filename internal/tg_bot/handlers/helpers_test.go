package handlers

import (
	"math"
	"strings"
	"testing"
	"time"

	"support_bot/internal/models"

	"github.com/google/uuid"
)

// TestFormatRun проверяет форматирование статуса, причины, ошибки и времени запуска.
func TestFormatRun(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 15, 4, 0, 0, time.Local)
	run := func(st models.RunStatus, reason, errText string) models.Run {
		return models.Run{
			Kind:       models.RunKindCron,
			Status:     st,
			Reason:     reason,
			Error:      errText,
			StartedAt:  t0,
			FinishedAt: t0.Add(3240 * time.Millisecond),
		}
	}

	tests := []struct {
		// name задаёт имя тестового случая.
		name string
		// in задаёт входной запуск отчёта.
		in models.Run
		// want задаёт ожидаемый результат.
		want string
	}{
		{
			"success",
			run(models.RunStatusSuccess, "", ""),
			"02.01 15:04 · cron · ✅ succeeded · 3.2s",
		},
		{
			"long error",
			run(models.RunStatusFailed, "", strings.Repeat("ы", 300)),
			"02.01 15:04 · cron · ❌ failed · 3.2s · " + strings.Repeat(
				"ы",
				200,
			) + "…",
		},
		{
			"escape", run(models.RunStatusFailed, "", "a<b"),
			"02.01 15:04 · cron · ❌ failed · 3.2s · a&lt;b",
		},
		{
			"reason", run(models.RunStatusSkipped, "evaluate", ""),
			"02.01 15:04 · cron · ⏭ skipped · 3.2s · evaluate",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatRun(tt.in); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// TestFormatRuns_Empty проверяет текст пустой истории запусков и экранирование имени отчёта.
func TestFormatRuns_Empty(t *testing.T) {
	got, _ := formatRuns("a<b", nil, nil)
	if !strings.Contains(got, "a&lt;b") ||
		!strings.HasSuffix(got, "Запусков пока нет.") {
		t.Errorf("unexpected: %q", got)
	}
}

func TestReportCallback(t *testing.T) {
	id := uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff")
	for _, step := range []string{choosePeriod, noPeriod, "t", "y", "w", "m"} {
		want := reportCallback{
			ID:       id,
			Revision: math.MaxInt64,
			Page:     math.MaxInt,
			Step:     step,
		}
		data := want.data(ReportGet)

		if len(data) > maxCallbackData {
			t.Fatalf("callback exceeds Telegram limit: %d bytes", len(data))
		}

		got, err := parseReportCallback(data)
		if err != nil || got != want {
			t.Fatalf("%q: got %+v, %v; want %+v", data, got, err, want)
		}
	}

	callback := reportCallback{ID: id, Revision: 7, Page: 2, Step: choosePeriod}
	markup := periodMarkup(callback, ReportGet, "back")

	for i, preset := range []string{"t", "y", "w", "m"} {
		got, err := parseReportCallback(
			markup.InlineKeyboard[i/2][i%2].CallbackData,
		)
		want := callback

		want.Step = preset

		if err != nil || got != want {
			t.Fatalf("preset %q: got %+v, %v; want %+v", preset, got, err, want)
		}
	}

	for _, data := range []string{
		"report_get;0;old_title;1;y",
		callback.data(ReportGet) + ";m",
		strings.ReplaceAll(callback.data(ReportGet), ";?", ";x"),
		strings.Repeat("x", maxCallbackData+1),
	} {
		if _, err := parseReportCallback(data); err == nil {
			t.Errorf("accepted malformed callback %q", data)
		}
	}
}
