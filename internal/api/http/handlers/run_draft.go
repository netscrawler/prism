package handlers

import (
	"encoding/json"
	"net/http"

	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"

	"github.com/google/uuid"
)

type draftInputBody struct {
	Mode           string                               `json:"mode"`
	DSL            runValue[json.RawMessage]            `json:"dsl"`
	ReportID       runValue[uuid.UUID]                  `json:"report_id"`
	ReportRevision runValue[int64]                      `json:"report_revision"`
	Period         runValue[runPeriodBody]              `json:"period"`
	Params         runValue[map[string]json.RawMessage] `json:"params"`
	ExportNodes    runValue[[]string]                   `json:"export_nodes"`
}

// TestDraft принимает снимок черновика без сохранения и доставки.
func (h *RunsHandler) TestDraft(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, failure := httplib.Decode[draftInputBody](r, maxBody)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		key, ok := runKey(w, r)
		if !ok {
			return
		}

		if body.Mode != string(models.RunKindTest) || !body.DSL.set ||
			body.ReportID.set != body.ReportRevision.set ||
			body.ReportID.set &&
				(body.ReportID.value == uuid.Nil || body.ReportRevision.value < 1) {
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
			DSL:            body.DSL.value,
			ReportID:       body.ReportID.value,
			ReportRevision: body.ReportRevision.value,
			Params:         body.Params.value,
			ExportNodes:    body.ExportNodes.value,
		}
		if body.Period.set {
			request.Period = body.Period.value.request()
		}

		h.enqueueWeb(w, r, key, request)
	}
}
