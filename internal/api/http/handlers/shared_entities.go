package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/pkg/httplib"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
)

// SharedEntitiesHandler обслуживает справочники доставки и расписания ЛК.
type SharedEntitiesHandler struct {
	forum    TopicForum
	store    *shareddelivery.Store
	maxBody  int64
	log      *slog.Logger
	location *time.Location
}

func NewSharedEntitiesHandler(
	store *shareddelivery.Store,
	maxBody int64,
	log *slog.Logger,
	location *time.Location,
	forum TopicForum,
) *SharedEntitiesHandler {
	return &SharedEntitiesHandler{
		forum:    forum,
		store:    store,
		maxBody:  maxBody,
		log:      log,
		location: location,
	}
}

func (h *SharedEntitiesHandler) responseEntity(
	entity shareddelivery.Entity,
	now time.Time,
) dto.SharedEntityResponse {
	response := dto.SharedEntityResponse{Entity: entity}
	if entity.Cron != nil {
		var err error

		response.NextRuns, err = h.nextRuns(*entity.Cron, now)
		if err != nil {
			// Старое выражение должно оставаться доступным для исправления.
			response.NextRuns = []time.Time{}
		}
	}

	return response
}

func (h *SharedEntitiesHandler) nextRuns(
	expression string,
	now time.Time,
) ([]time.Time, error) {
	const runCount = 5

	var invalid shareddelivery.ValidationError

	schedule := invalid.CheckCron(expression)
	if schedule == nil {
		return nil, &invalid
	}

	runs := make([]time.Time, 0, runCount)
	next := now.In(h.location)

	for range runCount {
		next = schedule.Next(next)
		if next.IsZero() {
			break
		}

		runs = append(runs, next.UTC())
	}

	return runs, nil
}

// PreviewCron рассчитывает ближайшие срабатывания без записи расписания.
func (h *SharedEntitiesHandler) PreviewCron(
	w http.ResponseWriter,
	r *http.Request,
) {
	input, herr := httplib.Decode[struct {
		Cron string `json:"cron"`
	}](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	runs, err := h.nextRuns(input.Cron, time.Now())
	if err != nil {
		h.writeError(w, r, shareddelivery.Cron, uuid.Nil, err)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, struct {
		NextRuns []time.Time `json:"next_runs"`
	}{runs}, "preview cron")
}

func (h *SharedEntitiesHandler) List(
	kind shareddelivery.Kind,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		page, herr := httplib.ParsePage(r, "purpose")
		if herr != nil {
			herr.WriteCtx(w, r)

			return
		}

		if strings.ContainsRune(page.Q, 0) {
			httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", "q must not contain NUL").
				WriteCtx(w, r)

			return
		}

		purpose := r.URL.Query()["purpose"]
		if len(purpose) > 1 || (len(purpose) == 1 && purpose[0] != "use") {
			httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", "Expected purpose=use").
				WriteCtx(w, r)

			return
		}

		items, total, err := h.store.ListForPurpose(
			r.Context(),
			kind,
			page.Q,
			int64(page.Limit),
			int64(page.Offset), len(purpose) == 1,
		)
		if err != nil {
			h.writeError(w, r, kind, uuid.Nil, err)

			return
		}

		now := time.Now()
		responses := make([]dto.SharedEntityResponse, 0, len(items))

		for _, entity := range items {
			responses = append(responses, h.responseEntity(entity, now))
		}

		respondJSON(
			w,
			r,
			h.log,
			http.StatusOK,
			httplib.NewList(responses, int(total)),
			"write shared entity list",
		)
	}
}

func (h *SharedEntitiesHandler) Get(kind shareddelivery.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := common.PathUUID(w, r, common.PathID)
		if !ok {
			return
		}

		entity, usage, err := h.store.Get(r.Context(), kind, id)
		if err != nil {
			h.writeError(w, r, kind, id, err)

			return
		}

		setSharedETag(w, kind, entity)
		respondJSON(w, r, h.log, http.StatusOK, dto.SharedEntityDetail{
			SharedEntityResponse: h.responseEntity(entity, time.Now()),
			Usage:                usage,
		}, "write shared entity detail")
	}
}

func (h *SharedEntitiesHandler) Create(
	kind shareddelivery.Kind,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		input, herr := h.decode(r, kind)
		if herr != nil {
			herr.WriteCtx(w, r)

			return
		}

		entity, err := h.store.Create(r.Context(), kind, input)
		if err != nil {
			h.writeError(w, r, kind, uuid.Nil, err)

			return
		}

		w.Header().Set(httplib.Location, r.URL.Path+"/"+entity.ID.String())
		setSharedETag(w, kind, entity)
		respondJSON(
			w,
			r,
			h.log,
			http.StatusCreated,
			h.responseEntity(entity, time.Now()),
			"write created shared entity",
		)
	}
}

func (h *SharedEntitiesHandler) Update(
	kind shareddelivery.Kind,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, revision, ok := h.sharedMutationTarget(w, r, kind)
		if !ok {
			return
		}

		input, herr := h.decode(r, kind)
		if herr != nil {
			herr.WriteCtx(w, r)

			return
		}

		entity, reports, err := h.store.Update(
			r.Context(),
			kind,
			id,
			revision,
			input,
		)
		if err != nil {
			h.writeError(w, r, kind, id, err)

			return
		}

		setSharedETag(w, kind, entity)
		respondJSON(w, r, h.log, http.StatusOK, dto.UpdatedSharedEntity{
			SharedEntityResponse: h.responseEntity(entity, time.Now()),
			Reports:              reports,
		}, "write updated shared entity")
	}
}

func (h *SharedEntitiesHandler) Delete(
	kind shareddelivery.Kind,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, revision, ok := h.sharedMutationTarget(w, r, kind)
		if !ok {
			return
		}

		status, err := h.store.Delete(r.Context(), kind, id, revision)
		if err != nil {
			h.writeError(w, r, kind, id, err)

			return
		}

		if status != nil {
			w.Header().
				Set(httplib.XSchedulerDesiredRevision, strconv.FormatInt(status.DesiredRevision, 10))
			w.Header().
				Set(httplib.XSchedulerAppliedRevision, strconv.FormatInt(status.AppliedRevision, 10))
		}

		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *SharedEntitiesHandler) decode(
	r *http.Request,
	kind shareddelivery.Kind,
) (shareddelivery.WriteInput, *httplib.HTTPError) {
	var (
		in  shareddelivery.WriteInput
		err *httplib.HTTPError
	)

	switch kind {
	case shareddelivery.Recipient:
		in.Recipient, err = httplib.Decode[shareddelivery.RecipientInput](
			r,
			h.maxBody,
		)

	case shareddelivery.Chat:
		in.Chat, err = httplib.Decode[shareddelivery.ChatInput](r, h.maxBody)
	case shareddelivery.Cron:
		in.Cron, err = httplib.Decode[shareddelivery.CronInput](r, h.maxBody)
	default:
		return in, httplib.ErrInternal
	}

	if err != nil && err.Code == http.StatusBadRequest {
		err = httplib.NewHTTPError(
			err.Code,
			err.Kind,
			"Invalid shared entity request body",
		)
	}

	return in, err
}

func (h *SharedEntitiesHandler) sharedMutationTarget(
	w http.ResponseWriter,
	r *http.Request,
	kind shareddelivery.Kind,
) (uuid.UUID, int64, bool) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return uuid.Nil, 0, false
	}

	if err := h.store.CheckWrite(
		r.Context(),
		kind,
		id,
		r.Method == http.MethodDelete,
	); err != nil {
		h.writeError(w, r, kind, id, err)

		return uuid.Nil, 0, false
	}

	revision, herr := httplib.ParseIfMatch(r, string(kind), id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return uuid.Nil, 0, false
	}

	return id, revision, true
}

func setSharedETag(
	w http.ResponseWriter,
	kind shareddelivery.Kind,
	entity shareddelivery.Entity,
) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(string(kind), entity.ID.String(), entity.Revision))
}

func (h *SharedEntitiesHandler) writeError(
	w http.ResponseWriter,
	r *http.Request,
	kind shareddelivery.Kind,
	id uuid.UUID,
	err error,
) {
	if validation, ok := errors.AsType[*shareddelivery.ValidationError](
		err,
	); ok {
		fields := make([]httplib.FieldError, 0, len(validation.Fields))
		for _, field := range validation.Fields {
			fields = append(
				fields,
				httplib.FieldError{
					Path:    &field.Path,
					Code:    field.Code,
					Message: field.Message,
				},
			)
		}

		httplib.ValidationError(fields).WriteCtx(w, r)

		return
	}

	if conflict, ok := errors.AsType[*shareddelivery.RevisionConflictError](
		err,
	); ok {
		httplib.VersionConflict(string(kind), id.String(), conflict.Current).
			WriteCtx(w, r)

		return
	}

	if inUse, ok := errors.AsType[*shareddelivery.InUseError](err); ok {
		conflict := httplib.NewHTTPError(
			http.StatusConflict,
			"resource_in_use",
			"Shared entity is in use",
		)

		conflict.Truncated = inUse.Usage.Incomplete

		for _, report := range inUse.Usage.Reports {
			conflict.Dependencies = append(
				conflict.Dependencies,
				httplib.Dependency{Type: "report", ID: report.ID},
			)
		}

		if inUse.Usage.Recipients != nil {
			for _, recipient := range *inUse.Usage.Recipients {
				conflict.Dependencies = append(
					conflict.Dependencies,
					httplib.Dependency{Type: "recipient", ID: recipient.ID},
				)
			}
		}

		for _, ruleID := range inUse.Usage.AlertRuleIDs {
			conflict.Dependencies = append(
				conflict.Dependencies,
				httplib.Dependency{Type: "alert_rule", ID: ruleID},
			)
		}

		appendRunDependencies(conflict, inUse.Usage.RunIDs)
		conflict.WriteCtx(w, r)

		return
	}

	if response, ok := httperrors.FromDomain(err); ok {
		response.WriteCtx(w, r)

		return
	}

	switch {
	case errors.Is(err, shareddelivery.ErrNotFound):
		httplib.ErrNotFound.WriteCtx(w, r)
	case errors.Is(err, shareddelivery.ErrKeyConflict):
		httplib.NewHTTPError(http.StatusConflict, "entity_key_conflict", "Shared entity key is already in use").
			WriteCtx(w, r)

	default:
		h.log.ErrorContext(r.Context(), "shared entity operation failed")
		httplib.ErrInternal.WriteCtx(w, r)
	}
}

func appendRunDependencies(conflict *httplib.HTTPError, ids []uuid.UUID) {
	for _, id := range ids {
		conflict.Dependencies = append(
			conflict.Dependencies,
			httplib.Dependency{
				Type: "run", ID: id,
			},
		)
	}
}
