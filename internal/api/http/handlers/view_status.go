package handlers

import (
	"errors"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/artifact"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

var errViewExpired = httplib.NewHTTPError(
	http.StatusGone, "view_expired", "View expired",
)

// ViewStatus проверяет ожидание наблюдателя и отдаёт ответ исходной операции.
func (h *RunsHandler) ViewStatus(w http.ResponseWriter, r *http.Request) {
	reportID, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	headers := r.Header.Values(httplib.XViewWait)
	if len(headers) != 1 {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	result, err := h.admission.ViewStatus(r.Context(), reportID, headers[0])
	switch {
	case errors.Is(err, service.ErrViewRevisionChanged):
		httplib.NewHTTPError(http.StatusConflict, "view_revision_changed", "Report revision changed").
			WriteCtx(w, r)

	case errors.Is(err, service.ErrViewSuperseded):
		httplib.NewHTTPError(http.StatusConflict, "view_superseded", "View superseded").
			WriteCtx(w, r)

	case errors.Is(err, service.ErrViewFailed):
		httplib.NewHTTPError(http.StatusConflict, "view_failed", "View failed").
			WriteCtx(w, r)

	case errors.Is(err, service.ErrViewExpired):
		errViewExpired.WriteCtx(w, r)

	case err != nil:
		h.writeDashboardLiveError(w, r, reportID, err)
	case result.Options != nil:
		if h.artifacts == nil {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		openErr := h.writeOptions(w, r, *result.Options)
		switch {
		case errors.Is(openErr, artifact.ErrExpired):
			errViewExpired.WriteCtx(w, r)
		case openErr != nil:
			httplib.NewHTTPError(http.StatusGone, "result_unavailable", "Artifact file is unavailable").
				WriteCtx(w, r)
		}

	default:
		h.writeLive(w, r, reportID, result.NodeID, result.Live)
	}
}
