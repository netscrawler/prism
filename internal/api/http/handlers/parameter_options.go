package handlers

import (
	"errors"
	"io"
	"net/http"
	"time"

	"support_bot/internal/api/http/authmw"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/service"

	"github.com/google/uuid"
)

// ParameterOptions принимает запрос вариантов с проверкой CSRF даже для GET.
func (h *RunsHandler) ParameterOptions(publicOrigin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		if !authmw.CheckCSRF(r, p, publicOrigin) {
			authmw.ErrCSRF.WriteCtx(w, r)

			return
		}

		reportID, ok := pathUUID(w, r, "id")
		if !ok {
			return
		}

		ctx := r.Context()
		if h.artifacts == nil {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		result, err := h.admission.ParameterOptions(
			ctx,
			reportID,
			r.PathValue("name"),
		)
		if err != nil {
			if ctx.Err() == nil {
				h.writeParameterOptionsError(w, r, reportID, err)
			}

			return
		}

		if result.Refreshing {
			reply := struct {
				Status string    `json:"status"`
				RunID  uuid.UUID `json:"run_id,omitzero"`
			}{Status: "refreshing", RunID: result.RunID}

			respondJSON(
				w,
				r,
				h.log,
				http.StatusAccepted,
				reply,
				"write options response",
			)

			return
		}

		file, err := h.artifacts.Open(result.Artifact, time.Now())
		if err != nil {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}
		defer file.Close()

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", "inline")
		w.Header().Set("X-Content-Type-Options", "nosniff")

		if _, err := io.Copy(w, file); err != nil && ctx.Err() == nil {
			h.log.WarnContext(ctx, "stream parameter options failed")
		}
	}
}

func (h *RunsHandler) writeParameterOptionsError(
	w http.ResponseWriter, r *http.Request, reportID uuid.UUID, err error,
) {
	switch {
	case errors.Is(err, service.ErrInvalidOptionsColumn):
		httplib.NewHTTPError(http.StatusUnprocessableEntity, "invalid_options_column",
			"Options source has no suitable column").
			WriteCtx(w, r)

	case errors.Is(err, service.ErrOptionsUnavailable):
		httplib.NewHTTPError(http.StatusConflict, "options_unavailable",
			"Parameter options are unavailable").WriteCtx(w, r)

	default:
		h.writeDashboardLiveError(w, r, reportID, err)
	}
}
