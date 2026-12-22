package handlers

import (
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"
)

// ListLDAPTombstones отдаёт страницу запретов для маршрута с users.manage.
func (h *UsersHandler) ListLDAPTombstones(
	w http.ResponseWriter,
	r *http.Request,
) {
	page, herr := httplib.ParsePage(r)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if page.Q != "" {
		httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", "q is not supported").
			WriteCtx(w, r)

		return
	}

	//nolint:gosec // ParsePage limits these values to a safe int32 range.
	items, total, err := h.admin.ListLDAPTombstones(
		r.Context(), int32(page.Limit), int32(page.Offset),
	)
	if err != nil {
		h.writeAdminErr(w, r, "list LDAP tombstones", "", err)

		return
	}

	out := make([]dto.LDAPTombstoneResponse, 0, len(items))
	for _, item := range items {
		out = append(out, dto.LDAPTombstoneResponse{
			ID:         item.ID,
			ObjectGUID: item.ObjectGUID,
			Login:      item.Login,
			DeletedAt: item.DeletedAt.UTC().
				Format("2006-01-02T15:04:05.000Z07:00"),
			DeletedBy: item.DeletedBy,
		})
	}

	if err := httplib.RespondJSON(
		w,
		http.StatusOK,
		httplib.NewList(out, int(total)),
	); err != nil {
		h.log.WarnContext(
			r.Context(),
			"write LDAP tombstones response",
			slog.Any("error", err),
		)
	}
}

// DeleteLDAPTombstone снимает указанный запрет через аудируемую операцию.
func (h *UsersHandler) DeleteLDAPTombstone(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if err := h.admin.DeleteLDAPTombstone(r.Context(), id); err != nil {
		h.writeAdminErr(w, r, "delete LDAP tombstone", id.String(), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
