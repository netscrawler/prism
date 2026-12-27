package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

const (
	connectionResource = "connection"
)

// ConnectionsHandler обслуживает просмотр и изменение подключений.
type ConnectionsHandler struct {
	service      *connection.Service
	checkLimiter *auth.ConnectionCheckLimiter
	maxBody      int64
	log          *slog.Logger
}

// NewConnectionsHandler создаёт HTTP-обработчик подключений.
func NewConnectionsHandler(
	service *connection.Service,
	checkLimiter *auth.ConnectionCheckLimiter,
	maxBody int64,
	log *slog.Logger,
) *ConnectionsHandler {
	return &ConnectionsHandler{
		service:      service,
		checkLimiter: checkLimiter,
		maxBody:      maxBody,
		log:          log,
	}
}

// List возвращает страницу подключений.
func (h *ConnectionsHandler) List(w http.ResponseWriter, r *http.Request) {
	page, herr := httplib.ParsePage(r, "kind", "mine")
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	mine, ok := sourceMine(w, r)
	if !ok {
		return
	}

	var kind connection.Kind

	if kinds, present := r.URL.Query()["kind"]; present {
		if len(kinds) != 1 || connection.Kind(kinds[0]).ConfigType() == nil {
			httplib.NewHTTPError(http.StatusBadRequest, "invalid_kind", "Expected one supported connection kind").
				WriteCtx(w, r)

			return
		}

		kind = connection.Kind(kinds[0])
	}

	details, total, err := h.service.List(r.Context(), connection.ListFilter{
		Kind:   kind,
		Mine:   mine,
		Query:  page.Q,
		Limit:  page.Limit,
		Offset: page.Offset,
	})
	if err != nil {
		connectionError(h.log, r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	items := make([]dto.ConnectionResponse, 0, len(details))
	for _, detail := range details {
		items = append(items, dto.ConnectionFrom(detail))
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write connections response",
	)
}

// Get возвращает подключение и связанные отчёты.
func (h *ConnectionsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathConnectionID)
	if !ok {
		return
	}

	detail, err := h.service.Get(r.Context(), id)
	if err != nil {
		connectionError(h.log, r, id, err).WriteCtx(w, r)

		return
	}

	h.writeDetail(w, r, http.StatusOK, detail, dto.ConnectionDetail{
		ConnectionResponse: dto.ConnectionFrom(detail),
		Usages:             dto.ConnectionUsages(detail.Usage),
		RunIDs:             detail.RunIDs,
	})
}

// Create создаёт подключение из переданных настроек.
func (h *ConnectionsHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := h.decodeInput(w, r)
	if !ok {
		return
	}

	detail, err := h.service.Create(r.Context(), input)
	if err != nil {
		connectionError(h.log, r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	w.Header().Set(httplib.Location, "/api/v1/connections/"+detail.ID.String())
	h.writeDetail(w, r, http.StatusCreated, detail, dto.ConnectionFrom(detail))
}

// Update заменяет открытые настройки и применяет изменения секретов.
func (h *ConnectionsHandler) Update(w http.ResponseWriter, r *http.Request) {
	input, ok := h.decodeInput(w, r)
	if !ok {
		return
	}

	id, revision, ok := connectionMutationTarget(w, r)
	if !ok {
		return
	}

	detail, err := h.service.Update(r.Context(), id, revision, input)
	if err != nil {
		connectionError(h.log, r, id, err).WriteCtx(w, r)

		return
	}

	h.writeDetail(w, r, http.StatusOK, detail, dto.UpdatedConnection{
		ConnectionResponse: dto.ConnectionFrom(detail),
		Affected:           dto.ConnectionUsages(detail.Usage),
	})
}

// DiscardDraft удаляет незакреплённые подключения автора черновика.
func (h *ConnectionsHandler) DiscardDraft(
	w http.ResponseWriter,
	r *http.Request,
) {
	if err := h.service.DiscardDraft(r.Context()); err != nil {
		connectionError(h.log, r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Delete удаляет подключение без зависимостей.
func (h *ConnectionsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := connectionMutationTarget(w, r)
	if !ok {
		return
	}

	if err := h.service.Delete(r.Context(), id, revision); err != nil {
		connectionError(h.log, r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func connectionMutationTarget(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, int64, bool) {
	id, ok := common.PathUUID(w, r, common.PathConnectionID)
	if !ok {
		return uuid.Nil, 0, false
	}

	revision, herr := httplib.ParseIfMatch(r, connectionResource, id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return uuid.Nil, 0, false
	}

	return id, revision, true
}

func (h *ConnectionsHandler) decodeInput(
	w http.ResponseWriter,
	r *http.Request,
) (connection.WriteInput, bool) {
	input, herr := httplib.Decode[dto.ConnectionRequest](r, h.maxBody)
	if herr != nil {
		// Ошибки декодирования включают имена полей и фрагменты запроса.
		if herr.Code == http.StatusBadRequest {
			herr = httplib.NewHTTPError(
				herr.Code,
				herr.Kind,
				"Invalid connection request body",
			)
		}

		herr.WriteCtx(w, r)

		return connection.WriteInput{}, false
	}

	return connection.WriteInput(input), true
}

func (h *ConnectionsHandler) writeDetail(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	detail connection.Detail,
	payload any,
) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(connectionResource, detail.ID.String(), detail.Revision))

	respondJSON(w, r, h.log, status, payload, "write connection response")
}

func connectionError(
	log *slog.Logger,
	r *http.Request,
	id uuid.UUID,
	err error,
) *httplib.HTTPError {
	if conflict, ok := errors.AsType[*connection.RevisionConflictError](
		err,
	); ok {
		if conflict.SecretID != uuid.Nil {
			return httplib.VersionConflict(
				secretResource,
				conflict.SecretID.String(),
				conflict.Current,
			)
		}

		return httplib.VersionConflict(
			connectionResource,
			id.String(),
			conflict.Current,
		)
	}

	if inUse, ok := errors.AsType[*connection.InUseError](err); ok {
		conflict := httplib.NewHTTPError(
			http.StatusConflict,
			"resource_in_use",
			"Connection is in use",
		)

		conflict.Dependencies = make(
			[]httplib.Dependency,
			0,
			len(inUse.Usage)+len(inUse.Connections)+len(inUse.RunIDs),
		)

		for _, usage := range inUse.Usage {
			conflict.Dependencies = append(
				conflict.Dependencies,
				httplib.Dependency{Type: "report", ID: usage.ReportID},
			)
		}

		for _, dependency := range inUse.Connections {
			conflict.Dependencies = append(
				conflict.Dependencies,
				httplib.Dependency{Type: connectionResource, ID: dependency},
			)
		}

		appendRunDependencies(conflict, inUse.RunIDs)

		return conflict
	}

	switch {
	case errors.Is(err, connection.ErrForbidden):
		return httplib.ErrForbidden
	case errors.Is(err, connection.ErrNotFound):
		return httplib.ErrNotFound
	case errors.Is(err, connection.ErrInvalidMutation):
		return httplib.ValidationFailed("Invalid connection settings")

	case errors.Is(err, connection.ErrSecretNameConflict):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"secret_name_conflict",
			"Secret name is already in use",
		)

	case errors.Is(err, connection.ErrNameConflict):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"connection_name_conflict",
			"Connection name is already in use",
		)

	case errors.Is(err, connection.ErrNoSecretsKey):
		return httplib.NewHTTPError(
			http.StatusServiceUnavailable,
			"secrets_key_unavailable",
			"Connection secrets key is unavailable",
		)

	default:
		log.ErrorContext(r.Context(), "connection operation failed")

		return httplib.ErrInternal
	}
}
