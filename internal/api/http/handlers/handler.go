package handlers

import (
	"context"
	"log/slog"

	"prism/internal/service"
)

// ReportProvider определяет получение сформированного отчёта.
type ReportProvider interface {
	// GenerateReport отдаёт результат отчёта, проверяя лимит IP перед генерацией.
	GenerateReport(
		ctx context.Context,
		hash [32]byte,
		req service.PublicRequest,
		allow func() error,
	) (service.PublicReport, error)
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
