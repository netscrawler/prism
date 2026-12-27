package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"

	"github.com/google/uuid"
)

// OpenOutput возвращает доступный HTML или принимает однократное формирование.
func (h *RunsHandler) OpenOutput(maxBodyBytes int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reportID, ok := common.PathUUID(w, r, common.PathID)
		if !ok {
			return
		}

		body, failure := httplib.Decode[dto.OutputViewRequest](r, maxBodyBytes)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		if body.ReportRevision < 1 {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected positive report_revision").
				WriteCtx(w, r)

			return
		}

		request := viewRequest(reportID, body.DashboardLiveRequest)

		request.ReportRevision = body.ReportRevision

		nodeID := r.PathValue(common.PathNodeID)

		result, err := h.admission.EnqueueOutputView(
			r.Context(),
			request,
			nodeID,
			h.artifacts,
		)
		if err != nil {
			h.writeDashboardLiveError(w, r, reportID, err)

			return
		}

		h.writeLive(w, r, reportID, nodeID, result)
	}
}

func viewRequest(
	id uuid.UUID,
	body dto.DashboardLiveRequest,
) runqueue.RunRequest {
	request := runqueue.RunRequest{ReportID: id, Params: body.Params.Value()}
	if body.Period.IsSet() {
		request.Period = body.Period.Value().Request()
	}

	return request
}

// RefreshDashboard возвращает кешированный результат или ставит живой запрос в очередь.
func (h *RunsHandler) RefreshDashboard(maxBodyBytes int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reportID, ok := common.PathUUID(w, r, common.PathID)
		if !ok {
			return
		}

		body, failure := httplib.Decode[dto.DashboardLiveRequest](
			r,
			maxBodyBytes,
		)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		request := viewRequest(reportID, body)
		nodeID := r.PathValue(common.PathNodeID)

		result, err := h.admission.EnqueueLive(
			r.Context(),
			request,
			nodeID,
			h.artifacts,
		)
		if err != nil {
			h.writeDashboardLiveError(w, r, reportID, err)

			return
		}

		h.writeLive(w, r, reportID, nodeID, result)
	}
}

func (h *RunsHandler) writeLive(
	w http.ResponseWriter,
	r *http.Request,
	reportID uuid.UUID,
	nodeID string,
	result service.DashboardLiveAdmission,
) {
	code := http.StatusOK
	reply := dto.DashboardLiveResponse{
		Status: "ready", NoData: result.NoData, RunID: result.RunID,
	}

	switch {
	case result.WaitID != "":
		reply.WaitID = result.WaitID
		code, reply.Status = http.StatusAccepted, "refreshing"

	case result.Unavailable:
		reply.Status = dto.ViewUnavailable
	default:
		reply.GeneratedAt = result.GeneratedAt
		reply.Revision = result.Revision
		reply.Cached = &result.Cached
	}

	switch {
	case result.ResultID != uuid.Nil && !result.NoData:
		path := "/api/v1/reports/%s/dashboards/%s/live/%s"
		if result.OutputView {
			path = "/api/v1/reports/%s/outputs/%s/view/%s"
		}

		reply.ResultURL = fmt.Sprintf(path, reportID, nodeID, result.ResultID)

	case result.FallbackRunID != uuid.Nil:
		reply.ResultURL = fmt.Sprintf(
			"/api/v1/reports/%s/dashboards/%s/versions/%s",
			reportID,
			nodeID,
			result.FallbackRunID,
		)
	}

	respondJSON(w, r, h.log, code, reply, "write dashboard live response")
}

func (h *RunsHandler) writeDashboardLiveError(
	w http.ResponseWriter, r *http.Request, reportID uuid.UUID, err error,
) {
	if errors.Is(err, service.ErrViewRevisionChanged) {
		httplib.NewHTTPError(http.StatusConflict, "view_revision_changed", "Report revision changed").
			WriteCtx(w, r)

		return
	}

	if errors.Is(err, service.ErrLiveDisabled) {
		httplib.NewHTTPError(http.StatusConflict, "live_disabled", "Live dashboard is disabled").
			WriteCtx(w, r)

		return
	}

	response := runAdmissionError(err, reportID)
	switch response.Code {
	case http.StatusTooManyRequests:
		w.Header().Set(httplib.RetryAfter, "5")
	case http.StatusInternalServerError:
		h.log.ErrorContext(r.Context(), "accept dashboard live request failed")
	}

	response.WriteCtx(w, r)
}

func (h *ReportsHandler) GetOutputView(w http.ResponseWriter, r *http.Request) {
	h.serveView(w, r, true)
}

func (h *ReportsHandler) GetLiveDashboard(
	w http.ResponseWriter,
	r *http.Request,
) {
	h.serveView(w, r, false)
}

func (h *ReportsHandler) serveView(
	w http.ResponseWriter,
	r *http.Request, outputView bool,
) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	reportID, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	resultID, ok := common.PathUUID(w, r, common.PathResultID)
	if !ok {
		return
	}

	result, err := h.reader.LiveDashboard(
		r.Context(),
		p,
		reportID,
		r.PathValue(common.PathNodeID),
		resultID, outputView,
	)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	if h.artifacts == nil {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	file, err := h.artifacts.Open(result.Artifact, time.Now())
	if err != nil {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}
	defer file.Close()

	if err := httplib.WriteDashboard(
		w,
		file,
		result.ScriptHashes,
	); err != nil &&
		r.Context().Err() == nil {
		h.log.WarnContext(r.Context(), "stream live dashboard failed")
	}
}
