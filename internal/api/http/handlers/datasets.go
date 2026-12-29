package handlers

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

const (
	datasetResource       = "dataset"
	datasetAccessResource = "dataset_access"
	datasetCreateAction   = "dataset.create"
)

// DatasetsHandler обслуживает каталог наборов данных и их назначения.
type DatasetsHandler struct {
	manager *service.DatasetManager
	log     *slog.Logger
}

// NewDatasetsHandler создаёт обработчик наборов данных кабинета.
func NewDatasetsHandler(
	manager *service.DatasetManager,
	log *slog.Logger,
) *DatasetsHandler {
	return &DatasetsHandler{manager: manager, log: log}
}

func datasetPage(
	r *http.Request,
	filters ...string,
) (httplib.Page, *httplib.HTTPError) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || query.Has("q") {
		return httplib.Page{}, invalidReportFilter(
			"expected limit and offset only",
		)
	}

	return httplib.ParsePage(r, filters...)
}

// List возвращает страницу видимых наборов без графов.
func (h *DatasetsHandler) List(w http.ResponseWriter, r *http.Request) {
	page, failure := datasetPage(r)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	items, total, err := h.manager.List(r.Context(), page.Limit, page.Offset)
	if err != nil {
		h.datasetError(r, uuid.Nil, err).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write dataset list",
	)
}

// Get возвращает карточку с учётом уровня доступа.
func (h *DatasetsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	item, err := h.manager.Get(r.Context(), id)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	setDatasetETag(w, id, item.Revision)
	respondJSON(w, r, h.log, http.StatusOK, item, "write dataset")
}

// AuditDenied записывает отказ роли до проверки назначений конкретного набора.
func (h *DatasetsHandler) AuditDenied(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		if !auth.HasPerm(p, auth.PermReportsWrite) {
			err := h.manager.AuditDenied(r.Context(), datasetAction(r))
			h.datasetError(r, uuid.Nil, err).WriteCtx(w, r)

			return
		}

		next.ServeHTTP(w, r)
	})
}

// GetAccess возвращает назначения и ETag для следующего изменения.
func (h *DatasetsHandler) GetAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	access, err := h.manager.GetAccess(r.Context(), id)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	w.Header().Set(httplib.HeaderETag,
		httplib.ETag(datasetAccessResource, id.String(), access.Revision))
	respondJSON(w, r, h.log, http.StatusOK, access, "write dataset access")
}

type datasetAccessKey struct{}

// DecodeDatasetAccess проверяет размер и синтаксис тела до аутентификации.
func DecodeDatasetAccess(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := decodeReportActionBody[struct {
				service.DatasetAccess

				Everyone jsontext.Value `json:"everyone"`
			}](w, r, maxBody)
			if body == nil {
				return
			}

			// Только явный null снимает общий доступ. Ошибку возвращаем после проверки ревизии.
			input := body.DatasetAccess

			input.InvalidEveryone = json.Unmarshal(
				body.Everyone,
				&input.Everyone,
			) != nil

			ctx := context.WithValue(r.Context(), datasetAccessKey{}, input)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// SetAccess заменяет назначения вместе с владельцем набора.
func (h *DatasetsHandler) SetAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if _, err := h.manager.GetAccess(r.Context(), id); err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	revision, failure := httplib.ParseIfMatch(
		r,
		datasetAccessResource,
		id.String(),
	)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	input, ok := r.Context().Value(datasetAccessKey{}).(service.DatasetAccess)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	err := h.manager.SetAccess(r.Context(), id, revision, input)
	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		httplib.VersionConflict(datasetAccessResource, id.String(), conflict.Current).
			WriteCtx(w, r)

		return
	}

	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// SetConnection подтверждает публикацию или запись по ETag подключения, DELETE отзывает оба разрешения.
func (h *DatasetsHandler) SetConnection(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	connectionID, ok := common.PathUUID(w, r, common.PathConnectionID)
	if !ok {
		return
	}

	ctx := r.Context()

	var revision int64

	if r.Method == http.MethodPut {
		var failure *httplib.HTTPError

		revision, failure = httplib.ParseIfMatch(
			r,
			connectionResource,
			connectionID.String(),
		)
		if failure != nil {
			if err := h.manager.CheckConnectionManager(
				ctx,
				id,
				connectionID,
			); err != nil {
				failure = h.datasetError(r, id, err)
			}

			failure.WriteCtx(w, r)

			return
		}
	}

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil ||
		len(query) != 0 &&
			(r.Method != http.MethodPut || len(query) != 1 || !query.Has("write")) {
		invalidReportFilter("expected write only on PUT").WriteCtx(w, r)

		return
	}

	write, failure := reportBoolFilter(query, "write")
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	err = h.manager.SetConnection(
		ctx,
		id,
		connectionID,
		revision,
		write != nil && *write,
	)
	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		httplib.VersionConflict(connectionResource, connectionID.String(), conflict.Current).
			WriteCtx(w, r)
	} else if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

// Lifecycle архивирует или удаляет свободный набор по его текущей ревизии.
func (h *DatasetsHandler) Lifecycle(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()
	remove := r.Method == http.MethodDelete

	revision, failure := httplib.ParseIfMatch(r, datasetResource, id.String())
	if failure != nil {
		if err := h.manager.CheckLifecycle(ctx, id, remove); err != nil {
			failure = h.datasetError(r, id, err)
		}

		failure.WriteCtx(w, r)

		return
	}

	if err := h.manager.Retire(ctx, id, revision, remove); err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	if !remove {
		setDatasetETag(w, id, revision+1)
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *DatasetsHandler) datasetError(
	r *http.Request,
	id uuid.UUID,
	err error,
) *httplib.HTTPError {
	if errors.Is(err, service.ErrDatasetInUse) {
		return httplib.NewHTTPError(
			http.StatusConflict, "dataset_in_use", "dataset is in use",
		)
	}

	if failure, ok := httperrors.FromDomain(err); ok {
		return failure
	}

	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		return httplib.VersionConflict(
			datasetResource,
			id.String(),
			conflict.Current,
		)
	}

	h.log.ErrorContext(r.Context(), "dataset operation failed")

	return httplib.ErrInternal
}

// GetSource возвращает доступное потребителю описание публикации.
func (h *DatasetsHandler) GetSource(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	var version int32

	if r.URL.RawQuery != "" {
		query, err := url.ParseQuery(r.URL.RawQuery)

		version, ok = common.ParseVersion(query.Get("version"))

		if err != nil || len(query) != 1 || len(query["version"]) != 1 || !ok {
			common.InvalidVersion().WriteCtx(w, r)

			return
		}
	}

	item, err := h.manager.Source(r.Context(), id, version)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, item, "write dataset source")
}
