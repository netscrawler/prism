package handlers

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"time"

	httperrors "support_bot/internal/api/http/errors"
	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
)

// GetGeneratedReportByToken обслуживает /api/v1/public/report/{token}.
func (h *Handler) GetGeneratedReportByToken(
	w http.ResponseWriter,
	r *http.Request,
) {
	encoded := r.PathValue("token")
	if len(encoded) != base64.RawURLEncoding.EncodedLen(32) {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	token, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(token) != 32 {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	report, err := h.rp.GenerateReport(r.Context(), sha256.Sum256(token))
	if r.Context().Err() != nil {
		return
	}

	if err != nil {
		h.writePublicReportError(w, r, err)

		return
	}

	httplib.File(w, report.FileName, report.Data)
}

func (h *Handler) writePublicReportError(
	w http.ResponseWriter,
	r *http.Request,
	err error,
) {
	switch {
	case errors.Is(err, auth.ErrLDAPUnavailable):
		httplib.NewHTTPError(http.StatusServiceUnavailable, "ldap_unavailable", "LDAP unavailable").
			WriteCtx(w, r)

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
		if limit, ok := errors.AsType[*service.PublicLinkRateLimitError](
			err,
		); ok {
			w.Header().
				Set("Retry-After", strconv.Itoa(int(limit.RetryAfter/time.Second)))
			httperrors.RateLimited().WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(r.Context(), "generate public report failed")
		httplib.ErrInternal.WriteCtx(w, r)
	}
}
