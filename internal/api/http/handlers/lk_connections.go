package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"support_bot/internal/api/http/dto"
	"support_bot/internal/auth"
	"support_bot/internal/connection"
	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
)

const (
	connectionResource = "connection"
	connectionIDPath   = "connection_id"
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

type connectionRequest struct {
	Name       string                     `json:"name"`
	Kind       connection.Kind            `json:"kind"`
	Properties map[string]json.RawMessage `json:"properties"`
	Secrets    map[string]json.RawMessage `json:"secrets"`
}

type connectionResponse struct {
	ID         uuid.UUID       `json:"id"`
	Name       string          `json:"name"`
	Kind       connection.Kind `json:"kind"`
	Source     connection.Mode `json:"source"`
	Revision   int64           `json:"revision,omitempty"`
	UpdatedAt  string          `json:"updated_at,omitempty"`
	Properties map[string]any  `json:"properties"`
	Secrets    map[string]bool `json:"secrets"`
}

type connectionUsage struct {
	ID       uuid.UUID `json:"report_id"`
	Name     string    `json:"report_name"`
	Archived bool      `json:"archived"`
	NodeIDs  []string  `json:"node_ids"`
}

// List возвращает страницу подключений.
func (h *ConnectionsHandler) List(w http.ResponseWriter, r *http.Request) {
	page, herr := httplib.ParsePage(r, "kind")
	if herr != nil {
		herr.WriteCtx(w, r)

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
		Kind: kind, Query: page.Q, Limit: page.Limit, Offset: page.Offset,
	})
	if err != nil {
		connectionError(h.log, r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	items := make([]connectionResponse, 0, len(details))
	for _, detail := range details {
		items = append(items, connectionDTO(detail))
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
	id, ok := pathUUID(w, r, connectionIDPath)
	if !ok {
		return
	}

	detail, err := h.service.Get(r.Context(), id)
	if err != nil {
		connectionError(h.log, r, id, err).WriteCtx(w, r)

		return
	}

	h.writeDetail(w, r, http.StatusOK, detail, struct {
		connectionResponse

		Usages []connectionUsage `json:"usages"`
		RunIDs []uuid.UUID       `json:"run_ids,omitempty"`
	}{connectionDTO(detail), connectionUsages(detail.Usage), detail.RunIDs})
}

// Create создаёт подключение из переданных настроек.
func (h *ConnectionsHandler) Create(w http.ResponseWriter, r *http.Request) {
	if h.configManaged(w, r) {
		return
	}

	input, ok := h.decodeInput(w, r)
	if !ok {
		return
	}

	detail, err := h.service.Create(r.Context(), input)
	if err != nil {
		connectionError(h.log, r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	w.Header().Set("Location", "/api/v1/lk/connections/"+detail.ID.String())
	h.writeDetail(w, r, http.StatusCreated, detail, connectionDTO(detail))
}

// Update заменяет открытые настройки и применяет изменения секретов.
func (h *ConnectionsHandler) Update(w http.ResponseWriter, r *http.Request) {
	if h.configManaged(w, r) {
		return
	}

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

	h.writeDetail(w, r, http.StatusOK, detail, struct {
		connectionResponse

		Affected []connectionUsage `json:"affected_reports"`
	}{connectionDTO(detail), connectionUsages(detail.Usage)})
}

// Delete удаляет подключение без зависимостей.
func (h *ConnectionsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	if h.configManaged(w, r) {
		return
	}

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
	id, ok := pathUUID(w, r, connectionIDPath)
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

func (h *ConnectionsHandler) configManaged(
	w http.ResponseWriter,
	r *http.Request,
) bool {
	if h.service.Mode() != connection.ConfigMode {
		return false
	}

	connectionError(
		h.log,
		r,
		uuid.Nil,
		connection.ErrManagedByConfig,
	).WriteCtx(w, r)

	return true
}

func (h *ConnectionsHandler) decodeInput(
	w http.ResponseWriter,
	r *http.Request,
) (connection.WriteInput, bool) {
	input, herr := httplib.Decode[connectionRequest](r, h.maxBody)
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
	if detail.Source == connection.DBMode {
		w.Header().
			Set("ETag", httplib.ETag(connectionResource, detail.ID.String(), detail.Revision))
	}

	respondJSON(w, r, h.log, status, payload, "write connection response")
}

func connectionDTO(detail connection.Detail) connectionResponse {
	item := connectionResponse{
		ID:         detail.ID,
		Name:       detail.Name,
		Kind:       detail.Kind,
		Source:     detail.Source,
		Properties: detail.Properties,
		Secrets:    detail.Secrets,
	}

	if detail.Source == connection.DBMode {
		item.Revision = detail.Revision

		if detail.UpdatedAt.Valid {
			item.UpdatedAt = detail.UpdatedAt.Time.UTC().Format(dto.TimeLayout)
		}
	}

	return item
}

func connectionUsages(usages []connection.Usage) []connectionUsage {
	items := make([]connectionUsage, 0, len(usages))
	for _, usage := range usages {
		nodes := usage.NodeIDs
		if nodes == nil {
			nodes = []string{}
		}

		items = append(items, connectionUsage{
			ID:       usage.ReportID,
			Name:     usage.ReportName,
			Archived: usage.Archived,
			NodeIDs:  nodes,
		})
	}

	return items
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
	case errors.Is(err, connection.ErrNotFound):
		return httplib.ErrNotFound
	case errors.Is(err, connection.ErrInvalidMutation):
		return httplib.ValidationFailed("Invalid connection settings")
	case errors.Is(err, connection.ErrManagedByConfig):
		return httplib.NewHTTPError(
			http.StatusConflict,
			"managed_by_config",
			"Connections are managed by config",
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
