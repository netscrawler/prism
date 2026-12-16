package handlers

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"support_bot/internal/api/http/authmw"
	httperrors "support_bot/internal/api/http/errors"
	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
)

// GetGeneratedReportByToken создаёт обработчик публичных отчётов с лимитом генерации по IP.
func (h *Handler) GetGeneratedReportByToken(
	trusted []netip.Prefix,
) http.HandlerFunc {
	limiter := auth.NewPublicIPLimiter()

	return func(w http.ResponseWriter, r *http.Request) {
		h.getGeneratedReportByToken(w, r, func() error {
			if ok, retry := limiter.Allow(authmw.ClientIP(r, trusted)); !ok {
				return &service.PublicLinkRateLimitError{RetryAfter: retry}
			}

			return nil
		})
	}
}

func (h *Handler) getGeneratedReportByToken(
	w http.ResponseWriter,
	r *http.Request,
	allow func() error,
) {
	hash, valid := publicTokenHash(r.PathValue("token"))
	if !valid {
		if err := allow(); err != nil {
			h.writePublicReportError(w, r, err)

			return
		}

		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	report, err := h.rp.GenerateReport(r.Context(), hash, allow)
	if report.Dashboard != nil {
		defer report.Dashboard.Close()
	}

	if r.Context().Err() != nil {
		return
	}

	if err != nil {
		h.writePublicReportError(w, r, err)

		return
	}

	if report.Dashboard != nil {
		w.Header().Set("Referrer-Policy", "no-referrer")

		if err := httplib.WriteDashboard(
			w,
			report.Dashboard,
			report.ScriptHashes,
		); err != nil &&
			r.Context().Err() == nil {
			h.log.WarnContext(r.Context(), "stream public dashboard failed")
		}

		return
	}

	httplib.File(w, report.FileName, report.Data)
}

func publicTokenHash(encoded string) ([32]byte, bool) {
	if len(encoded) != base64.RawURLEncoding.EncodedLen(32) {
		return [32]byte{}, false
	}

	token, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(token) != 32 {
		return [32]byte{}, false
	}

	return sha256.Sum256(token), true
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

	case errors.Is(err, service.ErrNoDashboardVersion):
		httplib.NewHTTPError(http.StatusNotFound, "no_version", "No default dashboard version").
			WriteCtx(w, r)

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
