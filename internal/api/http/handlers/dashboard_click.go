package handlers

import (
	"errors"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/store"
)

// DashboardClick возвращает серверное действие для показанной строки дашборда.
func (h *ReportsHandler) DashboardClick(maxBodyBytes int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		reportID, ok := common.PathUUID(w, r, common.PathID)
		if !ok {
			return
		}

		body, failure := httplib.Decode[dto.DashboardClickRequest](
			r,
			maxBodyBytes,
		)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		if body.RunID.IsSet() == body.ResultID.IsSet() ||
			body.BlockID == "" || !body.RowIndex.IsSet() || body.RowIndex.Value() < 0 {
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
			r.PathValue(common.PathNodeID),
			service.DashboardClickID{
				RunID:    body.RunID.Value(),
				ResultID: body.ResultID.Value(),
				BlockID:  body.BlockID,
				RowIndex: body.RowIndex.Value(),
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
