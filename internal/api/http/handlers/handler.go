package handlers

import (
	"context"
	"log/slog"

	"support_bot/internal/models"
)

// ReportProvider определяет получение сформированного отчёта.
type ReportProvider interface {
	// GenerateReport формирует отчёт по идентификатору и возвращает его содержимое.
	GenerateReport(ctx context.Context, reportID string) (models.Data, error)
}

// Handler обрабатывает публичные запросы к отчётам.
type Handler struct {
	// log журнал событий обработчика.
	log *slog.Logger

	// rp поставщик сформированных отчётов.
	rp ReportProvider
}

// NewHandler создаёт обработчик публичного API отчётов.
func NewHandler(rp ReportProvider, log *slog.Logger) *Handler {
	return &Handler{
		rp:  rp,
		log: log.With(slog.Any("module", "http_handler")),
	}
}
