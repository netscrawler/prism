package metrics

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"support_bot/internal/pkg/httplib"

	"github.com/mymmrac/telego/telegoapi"
)

// timeoutError имитирует сетевую ошибку тайм-аута.
type timeoutError struct{}

// Error возвращает текст тестовой сетевой ошибки.
func (timeoutError) Error() string { return "timeout" }

// Timeout сообщает, что тестовая ошибка вызвана тайм-аутом.
func (timeoutError) Timeout() bool { return true }

// Temporary сообщает, что тестовая ошибка временна.
func (timeoutError) Temporary() bool { return false }

// TestReason проверяет стабильные категории причин сбоев для метрик.
func TestReason(t *testing.T) {
	tests := []struct {
		// name — название проверяемой ошибки.
		name string
		// err — ошибка для классификации.
		err error
		// want — ожидаемая категория причины сбоя.
		want string
	}{
		{"nil", nil, ""},
		{"canceled", context.Canceled, "canceled"},
		{"deadline", context.DeadlineExceeded, "timeout"},
		{
			"wrapped deadline",
			fmt.Errorf("wrap: %w", context.DeadlineExceeded),
			"timeout",
		},
		{"net timeout", timeoutError{}, "timeout"},
		{"telegram 403", &telegoapi.Error{ErrorCode: 403}, "http_4xx"},
		{"telegram 502", &telegoapi.Error{ErrorCode: 502}, "http_5xx"},
		{
			"httplib 404",
			httplib.NewHTTPError(404, "not_found", "x"),
			"http_4xx",
		},
		{"other", errors.New("x"), "other"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Reason(tt.err); got != tt.want {
				t.Errorf("Reason() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestReportCtx проверяет запись и чтение имени отчёта из контекста.
func TestReportCtx(t *testing.T) {
	if got := ReportFrom(context.Background()); got != "" {
		t.Errorf("ReportFrom(empty) = %q", got)
	}

	if got := ReportFrom(
		WithReport(context.Background(), "daily"),
	); got != "daily" {
		t.Errorf("ReportFrom() = %q, want daily", got)
	}
}
