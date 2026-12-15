package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"support_bot/internal/api/http/common"
	"support_bot/internal/models"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/runqueue"
)

// GetGeneratedReportByID обслуживает /api/v1/public/report/{report_id}.
func (h *Handler) GetGeneratedReportByID(
	w http.ResponseWriter,
	r *http.Request,
) {
	reportID := r.PathValue(common.ReportIDPV)

	err := common.ValidateReportIDPV(reportID)
	if err != nil {
		httplib.NewHTTPError(
			http.StatusBadRequest,
			"invalid_path_param",
			"invalid report id",
		).WriteCtx(w, r)

		return
	}

	report, err := h.rp.GenerateReport(r.Context(), reportID)
	if err != nil {
		switch {
		case errors.Is(err, runqueue.ErrQueueFull):
			w.Header().Set("Retry-After", "5")
			httplib.NewHTTPError(http.StatusTooManyRequests, "queue_full", "run queue is full").
				WriteCtx(w, r)

		case errors.Is(err, runqueue.ErrRunTimeout):
			httplib.NewHTTPError(http.StatusGatewayTimeout, "run_timeout", "run timed out").
				WriteCtx(w, r)

		case errors.Is(err, runqueue.ErrPublicReportChanged):
			httplib.NewHTTPError(http.StatusConflict, "report_changed", "report changed; retry the request").
				WriteCtx(w, r)

		case errors.Is(err, runqueue.ErrExecutorUnavailable):
			httplib.NewHTTPError(http.StatusServiceUnavailable, "executor_unavailable", "run executor is unavailable").
				WriteCtx(w, r)

		case errors.Is(err, models.ErrNotFound):
			httplib.ErrNotFound.WriteCtx(w, r)

		case errors.Is(err, models.ErrLinkExpired):
			httplib.ErrGone.WriteCtx(w, r)

		default:
			h.log.ErrorContext(
				r.Context(),
				"generate report failed",
				slog.Any("error", err),
			)
			httplib.ErrInternal.WriteCtx(w, r)
		}

		return
	}

	httplib.File(w, report.FileName, report.Data)
}
