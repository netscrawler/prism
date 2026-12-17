package handlers

import (
	"errors"
	"net/http"

	"support_bot/internal/pkg/httplib"
	"support_bot/internal/service"
	"support_bot/internal/store"

	"github.com/google/uuid"
)

type dashboardClickInput struct {
	RunID    runValue[uuid.UUID] `json:"run_id"`
	ResultID runValue[uuid.UUID] `json:"result_id"`
	BlockID  string              `json:"block_id"`
	RowIndex runValue[int32]     `json:"row_index"`
}

// DashboardClick возвращает серверное действие для показанной строки дашборда.
func (h *ReportsHandler) DashboardClick(maxBodyBytes int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		reportID, ok := pathUUID(w, r, "id")
		if !ok {
			return
		}

		body, failure := httplib.Decode[dashboardClickInput](r, maxBodyBytes)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		if body.RunID.set == body.ResultID.set ||
			body.BlockID == "" || !body.RowIndex.set || body.RowIndex.value < 0 {
			httplib.NewHTTPError(
				http.StatusBadRequest,
				"bad_request",
				"Expected block_id, non-negative row_index and exactly one of run_id or result_id",
			).WriteCtx(w, r)

			return
		}

		result, err := h.reader.ResolveDashboardClick(
			r.Context(),
			p,
			reportID,
			r.PathValue("node_id"),
			service.DashboardClickID{
				RunID:    body.RunID.value,
				ResultID: body.ResultID.value,
				BlockID:  body.BlockID,
				RowIndex: body.RowIndex.value,
			},
		)
		if err != nil {
			if _, ok := errors.AsType[*store.RunValidationError](err); ok {
				runAdmissionError(err, reportID).WriteCtx(w, r)
			} else {
				h.writeReadError(w, r, err)
			}

			return
		}

		respondJSON(w, r, h.log, http.StatusOK, result, "write dashboard click")
	}
}
