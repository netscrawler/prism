package handlers

import (
	jsonv1 "encoding/json"
	"errors"
	"net/http"
	"path"

	"prism/internal/api/http/common"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

type dashboardFilters struct {
	Values map[string]jsonv1.RawMessage `json:"values"`
}

// Execute выполняет публикацию либо предпросмотр сохранённого черновика.
func (h *DashboardsHandler) Execute(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	input, ok := r.Context().Value(dashboardFiltersKey{}).(*service.DashboardQuery)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	run := h.manager.ExecuteFiltered
	if path.Base(r.Pattern) == dashboardPreviewPath {
		run = h.manager.Preview
	}

	result, err := run(r.Context(), id, *input)
	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	body, err := result.JSON()
	if err != nil {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if result.DraftRevision != 0 {
		setDashboardETag(w, id, result.DraftRevision)
	}

	w.Header().Set(httplib.ContentType, "application/json")

	if _, err := w.Write(body); err != nil {
		h.log.WarnContext(r.Context(), "write dashboard result", "error", err)
	}
}

// History открывает список публикаций, отдельную версию или пару для сравнения.
func (h *DashboardsHandler) History(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()

	var (
		body any
		err  error
	)

	switch path.Base(r.Pattern) {
	case dashboardVersionsPath:
		page, failure := datasetPage(r)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		items, total, listErr := h.manager.Versions(
			ctx,
			id,
			page.Limit,
			page.Offset,
		)

		body, err = httplib.NewList(items, total), listErr

	case "compare":
		from, to, ok := versionRange(w, r)
		if !ok {
			return
		}

		body, err = h.manager.Compare(ctx, id, int(from), int(to))

	default:
		version, ok := common.ReadPathVersion(w, r)
		if !ok {
			return
		}

		body, err = h.manager.Version(ctx, id, int(version))
	}

	if errors.Is(err, auth.ErrPermissionDenied) {
		err = h.manager.AuditDenied(ctx, dashboardAuditAction(r))
	}

	if err != nil {
		h.fail(w, r, id, err)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, body, "write dashboard history")
}
