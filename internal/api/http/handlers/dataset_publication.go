package handlers

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"path"
	"strconv"

	"prism/internal/api/http/common"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

type datasetBodyKey struct{}

func datasetAction(r *http.Request) string {
	if r.Method == http.MethodDelete {
		return "dataset.delete"
	}

	name := path.Base(r.Pattern)
	if name == "datasets" {
		return datasetCreateAction
	}

	return "dataset." + name
}

func requireEmptyBody(
	w http.ResponseWriter,
	r *http.Request,
	maxBody int64,
) bool {
	n, err := io.Copy(io.Discard, io.LimitReader(r.Body, maxBody+1))
	if n > maxBody {
		httplib.NewHTTPError(http.StatusRequestEntityTooLarge, "body_too_large", "request body exceeds maximum allowed size").
			WriteCtx(w, r)

		return false
	}

	if err != nil || n != 0 {
		invalidReportBody(w, r, "expected an empty body")

		return false
	}

	return true
}

// DecodeDatasetBody проверяет синтаксис тела и размер до аутентификации.
func DecodeDatasetBody(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()

			switch datasetAction(r) {
			case "dataset.publish",
				"dataset.archive",
				"dataset.delete",
				"dataset.refresh":
				if !requireEmptyBody(w, r, maxBody) {
					return
				}

				ctx = context.WithValue(ctx, datasetBodyKey{}, (*int)(nil))

			case "dataset.query", "dataset.results", "dataset.restore":
				body := decodeReportActionBody[service.DatasetQuery](
					w,
					r,
					maxBody,
				)
				if body == nil {
					return
				}

				if body.Version != nil &&
					(*body.Version < 1 || *body.Version > math.MaxInt32) {
					common.InvalidVersion().WriteCtx(w, r)

					return
				}

				ctx = context.WithValue(ctx, datasetBodyKey{}, body)

			case "dataset.rollback":
				body := decodeReportActionBody[struct {
					Version int32 `json:"version"`
				}](w, r, maxBody)
				if body == nil {
					return
				}

				if body.Version < 1 {
					common.InvalidVersion().WriteCtx(w, r)

					return
				}

				ctx = context.WithValue(
					ctx,
					datasetBodyKey{},
					new(int(body.Version)),
				)

			default:
				body := decodeReportActionBody[service.DatasetDraft](
					w,
					r,
					maxBody,
				)
				if body == nil {
					return
				}

				ctx = context.WithValue(ctx, datasetBodyKey{}, body)
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Refresh обновляет материализованные выходы последней публикации.
func (h *DatasetsHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if err := h.manager.Refresh(r.Context(), id); err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func datasetQuery(
	w http.ResponseWriter, r *http.Request,
) (uuid.UUID, *service.DatasetQuery) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return uuid.Nil, nil
	}

	input, ok := r.Context().Value(datasetBodyKey{}).(*service.DatasetQuery)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return uuid.Nil, nil
	}

	return id, input
}

// ResultHistory возвращает версии выбранной таблицы и комбинации параметров.
func (h *DatasetsHandler) ResultHistory(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, input := datasetQuery(w, r)
	if input == nil {
		return
	}

	items, err := h.manager.ResultHistory(r.Context(), id, *input)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.JSON{"items": items},
		"write dataset results",
	)
}

// RestoreResult восстанавливает данные и позицию загрузки выбранной версии.
func (h *DatasetsHandler) RestoreResult(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, input := datasetQuery(w, r)
	if input == nil {
		return
	}

	resultID, err := strconv.ParseInt(r.PathValue(common.PathResultID), 10, 64)
	if err != nil || resultID < 1 {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	if err := h.manager.RestoreResult(
		r.Context(),
		id,
		*input,
		resultID,
	); err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Query возвращает выбранную таблицу опубликованной версии.
func (h *DatasetsHandler) Query(w http.ResponseWriter, r *http.Request) {
	id, input := datasetQuery(w, r)
	if input == nil {
		return
	}

	data, err := h.manager.Query(r.Context(), id, *input)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	if data.Rows == nil {
		data.Rows = [][]any{}
	}

	// DuckDB может вернуть NaN и Inf. Не отправляем 200 до проверки всей таблицы.
	body, err := json.Marshal(data)
	if err != nil {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	w.Header().Set(httplib.ContentType, "application/json")

	if _, err := w.Write(body); err != nil {
		h.log.WarnContext(r.Context(), "write dataset result", "error", err)
	}
}

func setDatasetETag(w http.ResponseWriter, id uuid.UUID, revision int64) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(datasetResource, id.String(), revision))
}

func (h *DatasetsHandler) writeTarget(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, int64, bool) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return uuid.Nil, 0, false
	}

	revision, failure := httplib.ParseIfMatch(r, datasetResource, id.String())
	if failure != nil {
		item, err := h.manager.Get(r.Context(), id)
		if err != nil {
			failure = h.datasetError(r, id, err)
		} else if item.Level != "edit" && item.Level != "manage" {
			failure = h.datasetError(
				r,
				id,
				h.manager.AuditDenied(r.Context(), datasetAction(r)),
			)
		}

		failure.WriteCtx(w, r)

		return uuid.Nil, 0, false
	}

	return id, revision, true
}

// Create создаёт личный набор с первой ревизией черновика.
func (h *DatasetsHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := r.Context().Value(datasetBodyKey{}).(*service.DatasetDraft)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	id, err := h.manager.CreateDraft(r.Context(), *input)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	setDatasetETag(w, id, 1)
	respondJSON(
		w,
		r,
		h.log,
		http.StatusCreated,
		httplib.JSON{"id": id},
		"create dataset",
	)
}

// GetDraft возвращает редактору исходное определение и ревизию.
func (h *DatasetsHandler) GetDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	draft, revision, err := h.manager.Draft(r.Context(), id)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	setDatasetETag(w, id, revision)
	respondJSON(w, r, h.log, http.StatusOK, draft, "write dataset draft")
}

// SaveDraft заменяет черновик без публикации.
func (h *DatasetsHandler) SaveDraft(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := h.writeTarget(w, r)
	if !ok {
		return
	}

	input, ok := r.Context().Value(datasetBodyKey{}).(*service.DatasetDraft)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if err := h.manager.SaveDraft(
		r.Context(),
		id,
		revision,
		*input,
	); err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	setDatasetETag(w, id, revision+1)
	w.WriteHeader(http.StatusNoContent)
}

// Publish выпускает новую версию из черновика или выбранного снимка.
func (h *DatasetsHandler) Publish(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := h.writeTarget(w, r)
	if !ok {
		return
	}

	rollback, ok := r.Context().Value(datasetBodyKey{}).(*int)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	version, err := h.manager.Publish(r.Context(), id, revision, rollback)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	setDatasetETag(w, id, revision+1)
	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.JSON{"version": version},
		"publish dataset",
	)
}

// ListVersions возвращает страницу истории без графов.
func (h *DatasetsHandler) ListVersions(w http.ResponseWriter, r *http.Request) {
	listDatasetItems(w, r, h, h.manager.Versions)
}

// ListConsumers возвращает страницу видимых потребителей.
func (h *DatasetsHandler) ListConsumers(
	w http.ResponseWriter,
	r *http.Request,
) {
	listDatasetItems(w, r, h, h.manager.Consumers)
}

func listDatasetItems[T any](
	w http.ResponseWriter,
	r *http.Request,
	h *DatasetsHandler,
	list func(context.Context, uuid.UUID, int, int) ([]T, int, error),
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	page, failure := datasetPage(r)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	items, total, err := list(
		r.Context(),
		id,
		page.Limit,
		page.Offset,
	)
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write dataset items",
	)
}

// GetVersion возвращает снимок без кода и настроек узлов.
func (h *DatasetsHandler) GetVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	version, ok := common.ReadPathVersion(w, r)
	if !ok {
		return
	}

	item, err := h.manager.Version(r.Context(), id, int(version))
	if err != nil {
		h.datasetError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, item, "write dataset version")
}
