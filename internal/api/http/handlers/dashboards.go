package handlers

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"path"
	"strings"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

const (
	dashboardResource      = "dashboard"
	dashboardVersionsPath  = "versions"
	libraryResource        = "library_panel"
	dashboardDraftPath     = "draft"
	dashboardAccessPath    = "access"
	dashboardPreviewPath   = "preview"
	dashboardDuplicatePath = "duplicate"
)

// DashboardsHandler обслуживает самостоятельные дашборды кабинета.
type DashboardsHandler struct {
	manager *service.DashboardManager
	log     *slog.Logger
}

// NewDashboardsHandler создаёт обработчик каталога дашбордов.
func NewDashboardsHandler(
	manager *service.DashboardManager,
	log *slog.Logger,
) *DashboardsHandler {
	return &DashboardsHandler{manager: manager, log: log}
}

type (
	dashboardLinkKey     struct{}
	dashboardDeliveryKey struct{}
	dashboardDraftKey    struct{}
	dashboardFiltersKey  struct{}
	dashboardExportKey   struct{}
)

func dashboardBody[T any](
	w http.ResponseWriter,
	r *http.Request,
	maxBody int64,
	key any,
	next http.Handler,
) {
	if input := decodeReportActionBody[T](w, r, maxBody); input != nil {
		ctx := context.WithValue(r.Context(), key, input)
		next.ServeHTTP(w, r.WithContext(ctx))
	}
}

// DecodeDashboardBody проверяет тело до проверки сессии.
func DecodeDashboardBody(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch path.Base(r.Pattern) {
			case "export":
				dashboardBody[service.DashboardExportRequest](
					w,
					r,
					maxBody,
					dashboardExportKey{},
					next,
				)

				return

			case "delivery":
				if r.Method == http.MethodDelete {
					if requireEmptyBody(w, r, maxBody) {
						next.ServeHTTP(w, r)
					}
				} else {
					dashboardBody[service.DashboardDelivery](
						w,
						r,
						maxBody,
						dashboardDeliveryKey{},
						next,
					)
				}

				return

			case dashboardPreviewPath, "view":
				var input *service.DashboardQuery

				if path.Base(r.Pattern) == dashboardPreviewPath {
					filters := decodeReportActionBody[dashboardFilters](
						w,
						r,
						maxBody,
					)
					if filters == nil {
						return
					}

					input = &service.DashboardQuery{Values: filters.Values}
				} else {
					input = decodeReportActionBody[service.DashboardQuery](
						w,
						r,
						maxBody,
					)
				}

				if input != nil {
					ctx := context.WithValue(
						r.Context(),
						dashboardFiltersKey{},
						input,
					)
					next.ServeHTTP(w, r.WithContext(ctx))
				}

				return

			case "links":
				dashboardBody[service.DashboardLinkCreate](
					w,
					r,
					maxBody,
					dashboardLinkKey{},
					next,
				)

				return

			case "{link_id}", "archive",
				"publish",
				"rollback",
				dashboardDuplicatePath,
				"{connection_id}",
				"{dataset_id}":
				if requireEmptyBody(w, r, maxBody) {
					next.ServeHTTP(w, r)
				}

				return
			}

			body := decodeReportActionBody[struct {
				service.DashboardDraft

				Description jsontext.Value `json:"description"`
			}](
				w,
				r,
				maxBody,
			)
			if body == nil {
				return
			}

			input := &body.DashboardDraft
			if body.Description != nil &&
				(body.Description.Kind() != '"' || json.Unmarshal(body.Description, &input.Description) != nil) {
				invalidReportBody(w, r, "description must be a string")

				return
			}

			ctx := context.WithValue(r.Context(), dashboardDraftKey{}, input)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func dashboardResourceType(r *http.Request) string {
	if strings.Contains(r.Pattern, "/library-panels") {
		return libraryResource
	}

	return dashboardResource
}

func dashboardAuditAction(r *http.Request) string {
	action := path.Base(r.Pattern)
	switch action {
	case "dashboards":
		action = "create"
	case "{version}":
		action = dashboardVersionsPath
	}

	return "dashboard." + action
}

// AuditDenied фиксирует отказ по роли до проверки прав на объект.
func (h *DashboardsHandler) AuditDenied(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		if !auth.HasPerm(p, auth.PermReportsWrite) {
			var err error

			if dashboardResourceType(r) == libraryResource {
				err = h.manager.AuditLibraryDenied(
					r.Context(),
					libraryAction(r),
				)
			} else {
				err = h.manager.AuditDenied(
					r.Context(),
					dashboardAuditAction(r),
				)
			}

			h.fail(w, r, uuid.Nil, err)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func (h *DashboardsHandler) fail(
	w http.ResponseWriter,
	r *http.Request,
	id uuid.UUID,
	err error,
) {
	if failure, ok := httperrors.FromDomain(err); ok {
		failure.WriteCtx(w, r)
	} else if errors.Is(err, service.ErrViewRevisionChanged) {
		httplib.NewHTTPError(http.StatusConflict, "version_conflict", "dashboard publication changed").
			WriteCtx(w, r)

	} else if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		if conflict.Current == 0 {
			// При занятой библиотечной панели ревизия дашборда неизвестна.
			httplib.NewHTTPError(http.StatusConflict, "version_conflict", "linked library panel is being updated").
				WriteCtx(w, r)

			return
		}

		httplib.VersionConflict(dashboardResourceType(r), id.String(), conflict.Current).
			WriteCtx(w, r)
	} else {
		h.log.ErrorContext(r.Context(), "dashboard operation failed")
		httplib.ErrInternal.WriteCtx(w, r)
	}
}

func setDashboardETag(w http.ResponseWriter, id uuid.UUID, revision int64) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(dashboardResource, id.String(), revision))
}

// List возвращает страницу видимых дашбордов без черновиков.
func (h *DashboardsHandler) List(w http.ResponseWriter, r *http.Request) {
	page, failure := datasetPage(r, "published")
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	published, failure := reportBoolFilter(r.URL.Query(), "published")
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	items, total, err := h.manager.List(
		r.Context(),
		page.Limit,
		page.Offset,
		published != nil && *published,
	)
	if err != nil {
		h.fail(w, r, uuid.Nil, err)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write dashboard list",
	)
}

// Create сохраняет личный дашборд.
func (h *DashboardsHandler) Create(w http.ResponseWriter, r *http.Request) {
	input, ok := r.Context().Value(dashboardDraftKey{}).(*service.DashboardDraft)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	id, err := h.manager.CreateDraft(r.Context(), *input)
	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	h.created(w, r, id, r.URL.Path)
}

func (h *DashboardsHandler) created(
	w http.ResponseWriter,
	r *http.Request,
	id uuid.UUID,
	list string,
) {
	w.Header().Set(httplib.Location, list+"/"+id.String())
	setDashboardETag(w, id, 1)
	respondJSON(
		w,
		r,
		h.log,
		http.StatusCreated,
		httplib.JSON{common.PathID: id},
		"create dashboard",
	)
}

// Get возвращает карточку, черновик или назначения с общей ревизией.
func (h *DashboardsHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()

	var (
		body     any
		revision int64
		err      error
	)

	switch path.Base(r.Pattern) {
	case dashboardDraftPath:
		body, revision, err = h.manager.Draft(ctx, id)
	case dashboardAccessPath:
		var access service.DatasetAccess

		access, err = h.manager.GetAccess(ctx, id)
		body, revision = access, access.Revision

	default:
		var item service.DashboardItem

		item, err = h.manager.Get(ctx, id)
		body, revision = item, item.Revision
	}

	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	setDashboardETag(w, id, revision)
	respondJSON(w, r, h.log, http.StatusOK, body, "write dashboard")
}

// Update выполняет запись по общей ревизии дашборда.
func (h *DashboardsHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()
	action := path.Base(r.Pattern)

	revision, failure := httplib.ParseIfMatch(r, dashboardResource, id.String())
	if failure != nil {
		if err := h.manager.CheckWrite(
			ctx,
			id,
			"dashboard."+action,
		); err != nil {
			h.fail(w, r, id, err)
		} else {
			failure.WriteCtx(w, r)
		}

		return
	}

	var err error

	switch action {
	case dashboardDraftPath:
		input, ok := ctx.Value(dashboardDraftKey{}).(*service.DashboardDraft)
		if !ok {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		err = h.manager.SaveDraft(ctx, id, revision, *input)

	case dashboardAccessPath:
		input, ok := ctx.Value(datasetAccessKey{}).(service.DatasetAccess)
		if !ok {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		err = h.manager.SetAccess(ctx, id, revision, input)

	case "publish":
		err = h.manager.Publish(ctx, id, revision)
	case "rollback":
		version, ok := common.ReadPathVersion(w, r)
		if !ok {
			return
		}

		err = h.manager.Rollback(ctx, id, revision, int(version))

	case dashboardDuplicatePath:
		copyID, copyErr := h.manager.Duplicate(ctx, id, revision)
		if copyErr != nil {
			h.fail(w, r, id, copyErr)
		} else {
			h.created(w, r, copyID, path.Dir(path.Dir(r.URL.Path)))
		}

		return

	case "archive":
		err = h.manager.Archive(ctx, id, revision)
	default:
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	setDashboardETag(w, id, revision+1)
	w.WriteHeader(http.StatusNoContent)
}

// SetSource подтверждает доступ дашборда по ETag источника или отзывает его.
func (h *DashboardsHandler) SetSource(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	param, kind := common.PathConnectionID, connectionResource
	if r.PathValue(common.PathDatasetID) != "" {
		param, kind = common.PathDatasetID, datasetResource
	}

	sourceID, ok := common.PathUUID(w, r, param)
	if !ok {
		return
	}

	ctx := r.Context()

	var revision int64

	if r.Method == http.MethodPut {
		var failure *httplib.HTTPError

		revision, failure = httplib.ParseIfMatch(r, kind, sourceID.String())
		if failure != nil {
			if err := h.manager.CheckSourceManager(
				ctx,
				id,
				sourceID,
				kind,
			); err != nil {
				h.fail(w, r, id, err)
			} else {
				failure.WriteCtx(w, r)
			}

			return
		}
	}

	err := h.manager.SetSource(ctx, id, sourceID, kind, revision)
	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		httplib.VersionConflict(kind, sourceID.String(), conflict.Current).
			WriteCtx(w, r)
	} else if err != nil {
		h.fail(w, r, id, err)
	} else {
		w.WriteHeader(http.StatusNoContent)
	}
}

// CheckSources проверяет допуск к данным без выдачи документа и выполнения запросов.
func (h *DashboardsHandler) CheckSources(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if err := h.manager.CheckSources(r.Context(), id); err != nil {
		h.fail(w, r, id, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
