package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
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

const (
	runModeTelegram = "telegram"
	runModeEmail    = "email"
	runModeManual   = "manual"
)

type runInputKey struct{}

type runInput struct {
	key     string
	request runqueue.RunRequest
}

func runKey(w http.ResponseWriter, r *http.Request) (string, bool) {
	keys := r.Header.Values(httplib.IdempotencyKey)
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
			id, ok := common.PathUUID(w, r, common.PathID)
			if !ok {
				return
			}

			body, failure := httplib.Decode[dto.RunRequest](r, maxBody)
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

			personal := body.Mode == runModeEmail ||
				body.Mode == runModeTelegram
			if body.RecipientVersion.IsSet() != personal ||
				personal && body.RecipientVersion.Value() == "" {
				httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected recipient_version only for personal delivery").
					WriteCtx(w, r)

				return
			}

			if body.Mode != runModeManual && body.DeliveryVersion.IsSet() ||
				body.Mode == runModeManual && body.Confirm.Value() &&
					body.DeliveryVersion.Value() == "" {
				httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Expected delivery_version only for manual runs").
					WriteCtx(w, r)

				return
			}

			request := runqueue.RunRequest{
				DeliveryVersion:  body.DeliveryVersion.Value(),
				RecipientVersion: body.RecipientVersion.Value(),
				ReportID:         id,
				Mode:             body.Mode,
				ReportRevision:   body.ReportRevision,
				Params:           body.Params.Value(),
				ExportNodes:      body.ExportNodes.Value(),
				Destination:      body.Destination.Value(),
				Confirm:          body.Confirm.Value(),
			}
			if body.Period.IsSet() {
				request.Period = body.Period.Value().Request()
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
	case "file", runModeEmail, runModeTelegram, "test", runModeManual:
		return true
	default:
		return false
	}
}

// DeliveryVersion возвращает имена и версию назначений разрешённого ручного запуска.
func (h *RunsHandler) DeliveryVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	version, err := h.admission.DeliveryVersion(r.Context(), id)
	if err != nil {
		runAdmissionError(err, id).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		version,
		"write delivery version",
	)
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
			w.Header().Set(httplib.RetryAfter, "5")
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
	w.Header().Set(httplib.Location, statusURL)
	respondJSON(
		w,
		r,
		h.log,
		http.StatusAccepted,
		dto.AcceptedRun{RunID: id, StatusURL: statusURL},
		"write accepted run",
	)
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

	case errors.Is(err, service.ErrRunEmailUnavailable):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"email_unavailable",
			"Email is unavailable",
		)

	case errors.Is(err, store.ErrRunDeliveryChanged):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"delivery_changed",
			"Report delivery changed",
		)

	case errors.Is(err, store.ErrRunDeliveryUnavailable):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"delivery_unavailable",
			"Delivery channel is unavailable",
		)

	case errors.Is(err, service.ErrRunRecipientChanged):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"recipient_changed",
			"Recipient changed",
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
