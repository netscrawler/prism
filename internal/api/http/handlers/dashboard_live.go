package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"

	"github.com/google/uuid"
)

type dashboardLiveInput struct {
	Period runValue[runPeriodBody]              `json:"period"`
	Params runValue[map[string]json.RawMessage] `json:"params"`
}

type dashboardLiveResponse struct {
	Status    string    `json:"status"`
	WaitID    string    `json:"wait_id,omitempty"`
	ResultURL string    `json:"result_url,omitempty"`
	NoData    bool      `json:"no_data,omitempty"`
	RunID     uuid.UUID `json:"run_id,omitzero"`
}

// RefreshDashboard возвращает кешированный результат или ставит живой запрос в очередь.
func (h *RunsHandler) RefreshDashboard(maxBodyBytes int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		reportID, ok := pathUUID(w, r, "id")
		if !ok {
			return
		}

		body, failure := httplib.Decode[dashboardLiveInput](r, maxBodyBytes)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		request := runqueue.RunRequest{
			ReportID: reportID,
			Params:   body.Params.value,
		}
		if body.Period.set {
			request.Period = body.Period.value.request()
		}

		nodeID := r.PathValue("node_id")

		result, err := h.admission.EnqueueLive(r.Context(), request, nodeID)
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
	reply := dashboardLiveResponse{
		Status: "ready", NoData: result.NoData, RunID: result.RunID,
	}

	if result.WaitID != "" {
		reply.WaitID = result.WaitID
		code, reply.Status = http.StatusAccepted, "refreshing"
	}

	switch {
	case result.ResultID != uuid.Nil && !result.NoData:
		reply.ResultURL = fmt.Sprintf(
			"/api/v1/reports/%s/dashboards/%s/live/%s",
			reportID,
			nodeID,
			result.ResultID,
		)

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
	if errors.Is(err, service.ErrLiveDisabled) {
		httplib.NewHTTPError(http.StatusConflict, "live_disabled", "Live dashboard is disabled").
			WriteCtx(w, r)

		return
	}

	response := runAdmissionError(err, reportID)
	switch response.Code {
	case http.StatusTooManyRequests:
		w.Header().Set("Retry-After", "5")
	case http.StatusInternalServerError:
		h.log.ErrorContext(r.Context(), "accept dashboard live request failed")
	}

	response.WriteCtx(w, r)
}

// GetLiveDashboard отдаёт HTML живого результата с политикой CSP дашборда.
func (h *ReportsHandler) GetLiveDashboard(
	w http.ResponseWriter,
	r *http.Request,
) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	reportID, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	resultID, ok := pathUUID(w, r, "result_id")
	if !ok {
		return
	}

	result, err := h.reader.LiveDashboard(
		r.Context(),
		p,
		reportID,
		r.PathValue("node_id"),
		resultID,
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
