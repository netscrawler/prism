package handlers

import (
	"errors"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/web"

	"github.com/google/uuid"
)

// Links управляет ссылками от имени издателя.
func (h *DashboardsHandler) Links(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()
	switch r.Method {
	case http.MethodGet:
		items, err := h.manager.Links(ctx, id)
		if err != nil {
			h.fail(w, r, id, err)

			return
		}

		respondJSON(
			w,
			r,
			h.log,
			http.StatusOK,
			map[string]any{"items": items},
			"write dashboard links",
		)

	case http.MethodPost:
		input, ok := ctx.Value(dashboardLinkKey{}).(*service.DashboardLinkCreate)
		if !ok {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		token, err := h.manager.CreateLink(ctx, id, *input)
		if err != nil {
			h.fail(w, r, id, err)

			return
		}

		respondJSON(
			w,
			r,
			h.log,
			http.StatusCreated,
			map[string]string{"url": "/shared/dashboards/" + token},
			"write dashboard link",
		)

	case http.MethodDelete:
		linkID, ok := common.PathUUID(w, r, "link_id")
		if !ok {
			return
		}

		if err := h.manager.RevokeLink(ctx, id, linkID); err != nil {
			h.fail(w, r, id, err)

			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}

// SharedPage выставляет политику встраивания до загрузки приложения.
func (h *DashboardsHandler) SharedPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set(httplib.CacheControl, "no-store")

	if h == nil || r.URL.RawQuery != "" || r.URL.EscapedPath() != r.URL.Path {
		http.NotFound(w, r)

		return
	}

	origins, err := h.manager.LinkFrames(r.Context(), r.PathValue("token"))
	if err != nil {
		http.NotFound(w, r)

		return
	}

	web.SharedDashboard(w, r, origins)
}

// PublicView не использует права текущей сессии кабинета.
func (h *DashboardsHandler) PublicView(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")

		if h == nil || r.URL.RawQuery != "" {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		input := decodeReportActionBody[struct {
			service.DashboardQuery

			Password string `json:"password"`
		}](w, r, maxBody)
		if input == nil {
			return
		}

		result, err := h.manager.ExecutePublic(
			r.Context(),
			r.PathValue("token"),
			input.Password,
			input.DashboardQuery,
		)
		if errors.Is(err, service.ErrDashboardPassword) {
			httplib.ErrUnauthorized.WriteCtx(w, r)

			return
		}

		if err != nil {
			h.fail(w, r, uuid.Nil, err)

			return
		}

		h.writeResult(w, r, uuid.Nil, result)
	}
}
