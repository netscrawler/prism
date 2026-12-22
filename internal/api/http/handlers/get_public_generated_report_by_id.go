package handlers

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
)

// GetGeneratedReportByToken создаёт обработчик публичных отчётов с лимитом генерации по IP.
func (h *Handler) GetGeneratedReportByToken(
	trusted []netip.Prefix,
) http.HandlerFunc {
	limiter := auth.NewPublicIPLimiter()

	return func(w http.ResponseWriter, r *http.Request) {
		h.getGeneratedReportByToken(w, r, func() error {
			if ok, retry := limiter.Allow(httplib.ClientIP(r, trusted)); !ok {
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
	w.Header().Set(httplib.ReferrerPolicy, "no-referrer")
	w.Header().Set(httplib.CacheControl, "no-store")
	w.Header().Set(httplib.XContentTypeOptions, "nosniff")

	hash, valid := publicTokenHash(r.PathValue(common.PathToken))

	var request service.PublicRequest

	switch query := r.URL.RawQuery; query {
	case "":
	case "content=html":
		request.Content = true
	default:
		format, ok := strings.CutPrefix(query, "download=")

		valid = valid && ok && slices.Contains(layout.OutputFormats(), format)
		request.Download = layout.Format(format)
	}

	if !valid {
		if err := allow(); err != nil {
			h.writePublicReportError(w, r, err)

			return
		}

		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	report, err := h.rp.GenerateReport(r.Context(), hash, request, allow)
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

	if len(report.Downloads) > 0 {
		if err := writePublicView(w, report.Downloads); err != nil {
			h.log.WarnContext(r.Context(), "write public view failed")
		}

		return
	}

	var data io.Reader = report.Data

	if report.Dashboard != nil {
		data = report.Dashboard
	}

	if request.Content || report.Dashboard != nil && request.Download == "" {
		if err := httplib.WriteDashboard(
			w,
			data,
			report.ScriptHashes,
		); err != nil &&
			r.Context().Err() == nil {
			h.log.WarnContext(r.Context(), "stream public dashboard failed")
		}

		return
	}

	httplib.File(w, report.FileName, data)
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
		w.Header().Set(httplib.RetryAfter, "5")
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
				Set(httplib.RetryAfter, strconv.Itoa(int(limit.RetryAfter/time.Second)))
			httperrors.RateLimited().WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(r.Context(), "generate public report failed")
		httplib.ErrInternal.WriteCtx(w, r)
	}
}
