package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"

	"github.com/google/uuid"
)

type previewInputBody struct {
	Scope  runValue[string]                     `json:"scope"`
	Mode   string                               `json:"mode"`
	DSL    runValue[json.RawMessage]            `json:"dsl"`
	NodeID string                               `json:"node_id"`
	Period runValue[runPeriodBody]              `json:"period"`
	Params runValue[map[string]json.RawMessage] `json:"params"`
}

// Preview принимает задание на предпросмотр узла.
func (h *RunsHandler) Preview(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, failure := httplib.Decode[previewInputBody](r, maxBody)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		keys := r.Header.Values("Idempotency-Key")
		if len(keys) != 1 || runqueue.ValidateIdempotencyKey(keys[0]) != nil {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected one valid Idempotency-Key").
				WriteCtx(w, r)

			return
		}

		if body.Mode != string(models.RunKindPreview) || !body.DSL.set ||
			body.NodeID == "" {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected mode preview, DSL and node_id").
				WriteCtx(w, r)

			return
		}

		if body.Scope.set && body.Scope.value != "branch" {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected scope branch").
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
			Mode:        body.Mode,
			Scope:       body.Scope.value,
			DSL:         body.DSL.value,
			PreviewNode: body.NodeID,
			Params:      body.Params.value,
		}
		if body.Period.set {
			request.Period = body.Period.value.request()
		}

		id, err := h.admission.EnqueuePreview(r.Context(), keys[0], request)
		if err == nil {
			h.writeRunAccepted(w, r, id)

			return
		}

		response := runAdmissionError(err, uuid.Nil)
		switch {
		case errors.Is(err, runqueue.ErrAuthorBusy):
			response = httplib.NewHTTPError(
				http.StatusConflict,
				"run_in_progress",
				"User already has an unfinished preview",
			)

		case response.Code == http.StatusTooManyRequests:
			w.Header().Set("Retry-After", "5")
		case response.Code == http.StatusInternalServerError:
			h.log.ErrorContext(r.Context(), "accept node preview failed")
		}

		response.WriteCtx(w, r)
	}
}
