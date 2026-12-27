package handlers

import (
	"errors"
	"net/http"

	"prism/internal/api/http/dto"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"

	"github.com/google/uuid"
)

// Preview принимает задание на предпросмотр узла.
func (h *RunsHandler) Preview(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, failure := httplib.Decode[dto.RunPreviewRequest](r, maxBody)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		key, ok := runKey(w, r)
		if !ok {
			return
		}

		if body.Mode != string(models.RunKindPreview) || !body.DSL.IsSet() ||
			body.NodeID == "" {
			httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected mode preview, DSL and node_id").
				WriteCtx(w, r)

			return
		}

		if body.Scope.IsSet() && body.Scope.Value() != "branch" {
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
			Scope:       body.Scope.Value(),
			DSL:         body.DSL.Value(),
			PreviewNode: body.NodeID,
			Params:      body.Params.Value(),
		}
		if body.Sample.IsSet() || body.SampleDraftID.IsSet() {
			mode := body.Sample.Value()
			if request.Scope != "branch" ||
				(mode != "auto" && mode != "manual") ||
				body.SampleDraftID.Value() == uuid.Nil {
				httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected branch, sample auto or manual and sample_draft_id").
					WriteCtx(w, r)

				return
			}

			request.Sample = &runqueue.SourceSample{
				Mode:    mode,
				DraftID: body.SampleDraftID.Value(),
			}
		}

		if body.Period.IsSet() {
			request.Period = body.Period.Value().Request()
		}

		id, err := h.admission.EnqueuePreview(r.Context(), key, request)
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
			w.Header().Set(httplib.RetryAfter, "5")
		case response.Code == http.StatusInternalServerError:
			h.log.ErrorContext(r.Context(), "accept node preview failed")
		}

		response.WriteCtx(w, r)
	}
}
