package handlers

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/deps"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
)

const (
	secretResource       = "secret"
	secretDependencyType = "report"
)

// SecretsHandler управляет метаданными и записью секретов HTTP-источников.
type SecretsHandler struct {
	reader  *store.SecretStore
	writer  *service.SecretWriter
	maxBody int64
	log     *slog.Logger
}

func NewSecretsHandler(
	reader *store.SecretStore,
	writer *service.SecretWriter,
	maxBody int64,
	log *slog.Logger,
) *SecretsHandler {
	return &SecretsHandler{
		reader:  reader,
		writer:  writer,
		maxBody: maxBody,
		log:     log,
	}
}

// List возвращает страницу метаданных и места использования секретов.
func (h *SecretsHandler) List(w http.ResponseWriter, r *http.Request) {
	page, herr := httplib.ParsePage(r, "mine")
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if strings.ContainsRune(page.Q, 0) {
		httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", "q must not contain NUL").
			WriteCtx(w, r)

		return
	}

	mine, ok := sourceMine(w, r)
	if !ok {
		return
	}

	details, total, err := h.reader.ListMetadata(
		r.Context(),
		page.Q,
		int64(page.Limit),
		int64(page.Offset), mine,
	)
	if err != nil {
		h.secretError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	items := make([]dto.SecretResponse, len(details))
	for i, detail := range details {
		items[i] = secretDTO(detail)
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, int(total)),
		"write secrets response",
	)
}

// Get возвращает метаданные одного секрета.
func (h *SecretsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	detail, err := h.reader.Metadata(r.Context(), id)
	if err != nil {
		h.secretError(r, id, err).WriteCtx(w, r)

		return
	}

	h.writeDetail(w, r, http.StatusOK, detail)
}

// Create создаёт секрет с заданным именем, хостом и значением.
func (h *SecretsHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := decodeSecretRequest[dto.SecretCreateRequest](w, r, h.maxBody)
	if !ok {
		return
	}

	detail, err := h.writer.Create(
		r.Context(),
		input.Name,
		input.Host,
		input.Value,
	)
	if err != nil {
		h.secretError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	w.Header().
		Set(httplib.Location, r.URL.Path+"/"+uuid.UUID(detail.ID.Bytes).String())
	h.writeDetail(w, r, http.StatusCreated, detail)
}

// Update заменяет хост и значение секрета.
func (h *SecretsHandler) Update(w http.ResponseWriter, r *http.Request) {
	input, ok := decodeSecretRequest[dto.SecretReplaceRequest](w, r, h.maxBody)
	if !ok {
		return
	}

	id, revision, ok := secretMutationTarget(w, r)
	if !ok {
		return
	}

	detail, err := h.writer.Update(
		r.Context(), id, revision, input.Host, input.Value,
	)
	if err != nil {
		h.secretError(r, id, err).WriteCtx(w, r)

		return
	}

	h.writeDetail(w, r, http.StatusOK, detail)
}

// Delete удаляет секрет без зависимостей.
func (h *SecretsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := secretMutationTarget(w, r)
	if !ok {
		return
	}

	if err := h.writer.Delete(r.Context(), id, revision); err != nil {
		h.secretError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func secretMutationTarget(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, int64, bool) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return uuid.Nil, 0, false
	}

	revision, herr := httplib.ParseIfMatch(r, secretResource, id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return uuid.Nil, 0, false
	}

	return id, revision, true
}

func decodeSecretRequest[T any](
	w http.ResponseWriter,
	r *http.Request,
	maxBody int64,
) (T, bool) {
	input, herr := httplib.Decode[T](r, maxBody)
	if herr == nil {
		return input, true
	}

	// Декодер может включить в ошибку фрагменты тела запроса.
	if herr.Code == http.StatusBadRequest {
		herr = httplib.NewHTTPError(
			herr.Code,
			herr.Kind,
			"Invalid secret request body",
		)
	}

	herr.WriteCtx(w, r)

	return input, false
}

func (h *SecretsHandler) writeDetail(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	detail store.SecretDetails,
) {
	item := secretDTO(detail)
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(secretResource, item.ID.String(), item.Revision))
	respondJSON(w, r, h.log, status, item, "write secret response")
}

func secretDTO(detail store.SecretDetails) dto.SecretResponse {
	return dto.SecretResponse{
		Actions:   detail.Actions,
		ID:        uuid.UUID(detail.ID.Bytes),
		Name:      detail.Name,
		Host:      detail.Host,
		Revision:  detail.Revision,
		UpdatedAt: detail.UpdatedAt.Time.UTC().Format(dto.TimeLayout),
		UpdatedBy: dto.UpdateActorFrom(
			detail.UpdatedByID,
			detail.UpdatedByLogin,
		),
		Usages: secretReportUsages(detail.Usage),
		RunIDs: detail.RunIDs,
	}
}

func secretReportUsages(usages []deps.SecretUsage) []dto.ConnectionUsage {
	items := make([]dto.ConnectionUsage, 0)
	index := make(map[uuid.UUID]int)

	for _, usage := range usages {
		if !usage.Visible {
			continue
		}

		i, exists := index[usage.ReportID]
		if !exists {
			i = len(items)
			index[usage.ReportID] = i
			items = append(items, dto.ConnectionUsage{
				ID:       usage.ReportID,
				Name:     usage.ReportName,
				Archived: usage.Archived,
			})
		}

		items[i].NodeIDs = append(items[i].NodeIDs, usage.Node.ID)
	}

	return items
}

func (h *SecretsHandler) secretError(
	r *http.Request,
	id uuid.UUID,
	err error,
) *httplib.HTTPError {
	if response, ok := httperrors.FromDomain(err); ok {
		return response
	}

	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		return httplib.VersionConflict(
			secretResource,
			id.String(),
			conflict.Current,
		)
	}

	if invalid, ok := errors.AsType[*service.SecretValidationError](err); ok {
		return httplib.ValidationFailed(
			"Invalid secret settings",
			httplib.FieldError{
				Field: invalid.Field, Code: "invalid_" + invalid.Field,
				Message: invalid.Message,
			},
		)
	}

	if mismatch, ok := errors.AsType[*service.SecretHostConflictError](
		err,
	); ok {
		fields := make([]httplib.FieldError, 0, len(mismatch.Usage))
		for _, usage := range mismatch.Usage {
			if !usage.Visible {
				continue
			}

			fields = append(fields, httplib.FieldError{
				Path: new("/host"),
				Code: "secret_host_conflict",
				Message: fmt.Sprintf(
					"Incompatible with node %q in report %s",
					usage.Node.ID,
					usage.ReportID,
				),
			})
		}

		if len(fields) == 0 {
			fields = append(fields, httplib.FieldError{
				Path: new("/host"), Code: "secret_host_conflict",
				Message: "Хост несовместим с подключением в отчёте.",
			})
		}

		return httplib.ValidationFailed(
			"Secret host is incompatible with HTTP nodes",
			fields...)
	}

	if used, ok := errors.AsType[*service.SecretInUseError](err); ok {
		conflict := httplib.NewHTTPError(
			http.StatusConflict,
			"resource_in_use",
			"Secret is in use",
		)
		for _, usage := range secretReportUsages(used.Usage) {
			conflict.Dependencies = append(
				conflict.Dependencies,
				httplib.Dependency{Type: secretDependencyType, ID: usage.ID},
			)
		}

		for _, id := range used.Connections {
			conflict.Dependencies = append(
				conflict.Dependencies,
				httplib.Dependency{Type: connectionResource, ID: id},
			)
		}

		appendRunDependencies(conflict, used.RunIDs)

		return conflict
	}

	switch {
	case errors.Is(err, service.ErrSecretNameConflict):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"secret_name_conflict",
			"Secret name is already in use",
		)

	case errors.Is(err, service.ErrSecretsKeyUnavailable):
		return httplib.NewHTTPError(
			http.StatusServiceUnavailable,
			"secrets_key_unavailable",
			"Secrets key is unavailable",
		)

	default:
		h.log.ErrorContext(r.Context(), "secret operation failed")

		return httplib.ErrInternal
	}
}
