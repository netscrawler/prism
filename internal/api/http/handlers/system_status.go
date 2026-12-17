package handlers

import (
	"log/slog"
	"net/http"

	"support_bot/internal/pkg/httplib"
	"support_bot/internal/status"
)

// SystemStatus публикует снимок состояния сервиса.
func SystemStatus(
	collector *status.Collector,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := httplib.RespondJSON(
			w,
			http.StatusOK,
			collector.Collect(r.Context()),
		); err != nil {
			log.WarnContext(
				r.Context(),
				"write system status",
				slog.Any("error", err),
			)
		}
	}
}
