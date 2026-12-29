package handlers

import (
	"context"
	"net/http"
	"path"

	"prism/internal/api/http/common"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

type libraryPanelKey struct{}

// DecodeLibraryPanel проверяет форму и размер запроса до аутентификации.
func DecodeLibraryPanel(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := decodeReportActionBody[service.LibraryPanelWrite](
				w,
				r,
				maxBody,
			)
			if body != nil {
				body.MaxBodyBytes = maxBody

				ctx := context.WithValue(r.Context(), libraryPanelKey{}, body)
				next.ServeHTTP(w, r.WithContext(ctx))
			}
		})
	}
}

func libraryAction(r *http.Request) string {
	switch path.Base(r.Pattern) {
	case dashboardAccessPath:
		return "library_panel.access"
	case dashboardVersionsPath:
		return "library_panel.versions"
	}

	switch r.Method {
	case http.MethodPost:
		return "library_panel.create"
	case http.MethodPut:
		return "library_panel.update"
	default:
		return "library_panel.read"
	}
}

func setLibraryETag(w http.ResponseWriter, id uuid.UUID, revision int64) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(libraryResource, id.String(), revision))
}

// LibraryList возвращает каталог панелей или историю одной панели.
func (h *DashboardsHandler) LibraryList(
	w http.ResponseWriter,
	r *http.Request,
) {
	page, failure := datasetPage(r)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	var (
		body any
		err  error
	)

	if r.PathValue(common.PathID) != "" {
		id, ok := common.PathUUID(w, r, common.PathID)
		if !ok {
			return
		}

		versions, total, listErr := h.manager.LibraryVersions(
			r.Context(),
			id,
			page.Limit,
			page.Offset,
		)

		body, err = httplib.NewList(versions, total), listErr
	} else {
		items, total, listErr := h.manager.ListLibraryPanels(
			r.Context(),
			page.Limit,
			page.Offset,
		)

		body, err = httplib.NewList(items, total), listErr
	}

	if err != nil {
		h.fail(w, r, uuid.Nil, err)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, body, "write library list")
}

// LibraryGet возвращает объект или его назначения с общей ревизией.
func (h *DashboardsHandler) LibraryGet(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	var (
		body     any
		revision int64
		err      error
	)

	if path.Base(r.Pattern) == dashboardAccessPath {
		var access service.DatasetAccess

		access, err = h.manager.GetLibraryAccess(r.Context(), id)
		body, revision = access, access.Revision
	} else {
		var panel service.LibraryPanel

		panel, err = h.manager.GetLibraryPanel(r.Context(), id)
		body, revision = panel, panel.Revision
	}

	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	setLibraryETag(w, id, revision)
	respondJSON(w, r, h.log, http.StatusOK, body, "write library panel")
}

// LibraryCreate сохраняет первую версию личной панели.
func (h *DashboardsHandler) LibraryCreate(
	w http.ResponseWriter,
	r *http.Request,
) {
	input, ok := r.Context().Value(libraryPanelKey{}).(*service.LibraryPanelWrite)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	id, err := h.manager.CreateLibraryPanel(r.Context(), *input)
	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	w.Header().Set(httplib.Location, r.URL.Path+"/"+id.String())
	setLibraryETag(w, id, 1)
	respondJSON(
		w,
		r,
		h.log,
		http.StatusCreated,
		httplib.JSON{common.PathID: id},
		"create library panel",
	)
}

// LibrarySave выпускает версию панели или заменяет назначения по общей ревизии.
func (h *DashboardsHandler) LibrarySave(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()
	manage := path.Base(r.Pattern) == dashboardAccessPath

	revision, failure := httplib.ParseIfMatch(r, libraryResource, id.String())
	if failure != nil {
		if err := h.manager.CheckLibraryWrite(ctx, id, manage); err != nil {
			h.fail(w, r, id, err)
		} else {
			failure.WriteCtx(w, r)
		}

		return
	}

	var err error

	if manage {
		input, valid := ctx.Value(datasetAccessKey{}).(service.DatasetAccess)
		if !valid {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		err = h.manager.SetLibraryAccess(ctx, id, revision, input)
	} else {
		input, valid := ctx.Value(libraryPanelKey{}).(*service.LibraryPanelWrite)
		if !valid {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		err = h.manager.SaveLibraryPanel(ctx, id, revision, *input)
	}

	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	setLibraryETag(w, id, revision+1)
	w.WriteHeader(http.StatusNoContent)
}
