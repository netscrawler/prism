package handlers

import (
	"net/http"

	"prism/internal/api/http/dto"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"

	"github.com/google/uuid"
)

// TestDraft принимает снимок черновика без сохранения и доставки.
func (h *RunsHandler) TestDraft(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, failure := httplib.Decode[dto.RunDraftRequest](r, maxBody)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		key, ok := runKey(w, r)
		if !ok {
			return
		}

		if body.Mode != string(models.RunKindTest) || !body.DSL.IsSet() ||
			body.ReportID.IsSet() != body.ReportRevision.IsSet() ||
			body.ReportID.IsSet() &&
				(body.ReportID.Value() == uuid.Nil || body.ReportRevision.Value() < 1) {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected mode test, DSL and optional report_id with positive report_revision").
				WriteCtx(w, r)

			return
		}

		if h.artifacts == nil {
			runAdmissionError(
				runqueue.ErrExecutorUnavailable,
				uuid.Nil,
			).WriteCtx(w, r)

			return
		}

		request := runqueue.RunRequest{
			Mode:           body.Mode,
			DSL:            body.DSL.Value(),
			ReportID:       body.ReportID.Value(),
			ReportRevision: body.ReportRevision.Value(),
			Params:         body.Params.Value(),
			ExportNodes:    body.ExportNodes.Value(),
		}
		if body.Period.IsSet() {
			request.Period = body.Period.Value().Request()
		}

		h.enqueueWeb(w, r, key, request)
	}
}
