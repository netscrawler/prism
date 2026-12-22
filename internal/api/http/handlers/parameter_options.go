package handlers

import (
	"errors"
	"io"
	"net/http"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

// ParameterOptions принимает запрос вариантов с проверкой CSRF даже для GET.
func (h *RunsHandler) ParameterOptions(publicOrigin string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		if !common.CheckCSRF(r, p, publicOrigin) {
			common.ErrCSRF.WriteCtx(w, r)

			return
		}

		reportID, ok := common.PathUUID(w, r, common.PathID)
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
			r.PathValue(common.PathName),
		)
		if err != nil {
			if ctx.Err() == nil {
				h.writeParameterOptionsError(w, r, reportID, err)
			}

			return
		}

		if result.WaitID != "" {
			respondJSON(
				w,
				r,
				h.log,
				http.StatusAccepted,
				dto.DashboardLiveResponse{
					Status: "refreshing",
					WaitID: result.WaitID,
					RunID:  result.RunID,
				},
				"write options response",
			)

			return
		}

		if err := h.writeOptions(w, r, result.Artifact); err != nil {
			httplib.ErrNotFound.WriteCtx(w, r)
		}
	}
}

func (h *RunsHandler) writeOptions(
	w http.ResponseWriter,
	r *http.Request,
	options sqlcgen.Artifact,
) error {
	ctx := r.Context()

	file, err := h.artifacts.Open(options, time.Now())
	if err != nil {
		return err
	}

	defer file.Close()

	w.Header().Set(httplib.ContentType, "application/json")
	w.Header().Set(httplib.ContentDisposition, "inline")
	w.Header().Set(httplib.XContentTypeOptions, "nosniff")

	if _, err := io.Copy(w, file); err != nil && ctx.Err() == nil {
		h.log.WarnContext(ctx, "stream parameter options failed")
	}

	return nil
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
