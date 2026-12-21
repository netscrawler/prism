package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"

	httperrors "prism/internal/api/http/errors"
	"prism/internal/artifact"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/runqueue"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
)

// RunsHandler принимает пользовательские запуски отчётов.
type RunsHandler struct {
	admission *service.RunAdmission
	store     *store.RunStore
	artifacts *artifact.Store
	log       *slog.Logger
}

// NewRunsHandler связывает маршрут с приёмом в долговечную очередь.
func NewRunsHandler(
	admission *service.RunAdmission,
	journal *store.RunStore,
	artifacts *artifact.Store,
	log *slog.Logger,
) *RunsHandler {
	return &RunsHandler{
		admission: admission,
		store:     journal,
		artifacts: artifacts,
		log:       log,
	}
}

type runInputKey struct{}

type runInput struct {
	key     string
	request runqueue.RunRequest
}

type runInputBody struct {
	Mode           string                               `json:"mode"`
	ReportRevision int64                                `json:"report_revision"`
	Period         runValue[runPeriodBody]              `json:"period"`
	Params         runValue[map[string]json.RawMessage] `json:"params"`
	ExportNodes    runValue[[]string]                   `json:"export_nodes"`
	Destination    runValue[*string]                    `json:"destination"`
	Confirm        runValue[bool]                       `json:"confirm"`
}

type runPeriodBody struct {
	Preset runValue[*string] `json:"preset"`
	From   runValue[*string] `json:"from"`
	To     runValue[*string] `json:"to"`
}

func (period runPeriodBody) request() *models.PeriodRequest {
	return &models.PeriodRequest{
		Preset: period.Preset.value,
		From:   period.From.value,
		To:     period.To.value,
	}
}

type runValue[T any] struct {
	value T
	set   bool
}

func (v *runValue[T]) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(raw, []byte("null")) {
		return errors.New("null is not allowed in a run request")
	}

	v.set = true

	return jsonv2.Unmarshal(raw, &v.value, jsonv2.RejectUnknownMembers(true))
}

func runKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || runqueue.ValidateIdempotencyKey(keys[0]) != nil {
		httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected one valid Idempotency-Key").
			WriteCtx(w, r)

		return "", false
	}

	return keys[0], true
}

// DecodeRunInput проверяет синтаксис тела, идентификатор и ключ до аутентификации.
func DecodeRunInput(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id, ok := pathUUID(w, r, "id")
			if !ok {
				return
			}

			body, failure := httplib.Decode[runInputBody](r, maxBody)
			if failure != nil {
				failure.WriteCtx(w, r)

				return
			}

			key, ok := runKey(w, r)
			if !ok {
				return
			}

			if !knownRunMode(body.Mode) || body.ReportRevision < 1 {
				httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected a valid mode and positive report_revision").
					WriteCtx(w, r)

				return
			}

			request := runqueue.RunRequest{
				ReportID:       id,
				Mode:           body.Mode,
				ReportRevision: body.ReportRevision,
				Params:         body.Params.value,
				ExportNodes:    body.ExportNodes.value,
				Destination:    body.Destination.value,
				Confirm:        body.Confirm.value,
			}
			if body.Period.set {
				request.Period = body.Period.value.request()
			}

			ctx := context.WithValue(
				r.Context(),
				runInputKey{},
				runInput{key: key, request: request},
			)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func knownRunMode(mode string) bool {
	switch mode {
	case "file", "telegram", "test", "manual":
		return true
	default:
		return false
	}
}

// Create возвращает идентификатор принятого запуска и URL его состояния.
func (h *RunsHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := r.Context().Value(runInputKey{}).(runInput)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	h.enqueueWeb(w, r, input.key, input.request)
}

func (h *RunsHandler) enqueueWeb(
	w http.ResponseWriter,
	r *http.Request,
	key string,
	request runqueue.RunRequest,
) {
	id, err := h.admission.EnqueueWeb(r.Context(), key, request)
	if err != nil {
		response := runAdmissionError(err, request.ReportID)
		switch response.Code {
		case http.StatusTooManyRequests:
			w.Header().Set("Retry-After", "5")
		case http.StatusInternalServerError:
			h.log.ErrorContext(r.Context(), "accept report run failed")
		}

		response.WriteCtx(w, r)

		return
	}

	h.writeRunAccepted(w, r, id)
}

func (h *RunsHandler) writeRunAccepted(
	w http.ResponseWriter,
	r *http.Request,
	id uuid.UUID,
) {
	statusURL := runStatusURL(id)
	w.Header().Set("Location", statusURL)
	respondJSON(w, r, h.log, http.StatusAccepted, struct {
		RunID     uuid.UUID `json:"run_id"`
		StatusURL string    `json:"status_url"`
	}{RunID: id, StatusURL: statusURL}, "write accepted run")
}

func runAdmissionError(err error, reportID uuid.UUID) *httplib.HTTPError {
	if failure, ok := errors.AsType[*store.RunValidationError](err); ok {
		fields := make([]httplib.FieldError, 0, len(failure.Fields))
		for _, field := range failure.Fields {
			fields = append(
				fields,
				httplib.FieldError{
					Path:    new(field.Path),
					Code:    field.Code,
					Message: field.Message,
				},
			)
		}

		response := httplib.ValidationError(fields)

		response.Truncated = failure.Truncated

		return response
	}

	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		return httplib.VersionConflict(
			reportObjectType,
			reportID.String(),
			conflict.Current,
		)
	}

	switch {
	case errors.Is(err, service.ErrRunConfirmationRequired):
		return httplib.NewHTTPError(
			http.StatusBadRequest,
			"confirmation_required",
			"Manual run requires confirmation",
		)

	case errors.Is(err, service.ErrReportArchived):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"report_archived",
			"Report is archived",
		)

	case errors.Is(err, service.ErrRunReportInactive):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"report_inactive",
			"Report is inactive",
		)

	case errors.Is(err, service.ErrRunTelegramNotLinked):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"telegram_not_linked",
			"Telegram is not linked",
		)

	case errors.Is(err, runqueue.ErrIdempotencyConflict):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"idempotency_conflict",
			"Idempotency-Key was used for another request",
		)

	case errors.Is(err, runqueue.ErrAuthorBusy):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"run_in_progress",
			"User already has an unfinished run of this report",
		)

	case errors.Is(err, runqueue.ErrBusy):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"production_run_in_progress",
			"Report already has an unfinished production run",
		)

	case errors.Is(err, store.ErrNothingToDeliver):
		return httplib.NewHTTPError(
			http.StatusUnprocessableEntity,
			"nothing_to_deliver",
			"No files can be delivered to Telegram",
		)

	case errors.Is(err, store.ErrRunTargetRequired):
		return httplib.ValidationError([]httplib.FieldError{
			{
				Path:    new(""),
				Code:    "no_recipients",
				Message: "Manual run requires a recipient or dashboard.",
			},
		})

	case errors.Is(err, runqueue.ErrQueueFull):
		return httplib.NewHTTPError(
			http.StatusTooManyRequests,
			"queue_full",
			"Run queue is full",
		)

	case errors.Is(err, runqueue.ErrExecutorUnavailable):
		return httplib.NewHTTPError(
			http.StatusServiceUnavailable,
			"executor_unavailable",
			"Run executor is unavailable",
		)

	default:
		if response, ok := httperrors.FromDomain(err); ok {
			return response
		}

		return httplib.ErrInternal
	}
}
