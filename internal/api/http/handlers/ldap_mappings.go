package handlers

import (
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

const (
	// ldapMappingResource задаёт тип ресурса в ETag.
	ldapMappingResource = "ldap_mapping"
)

// ListLDAPMappings возвращает страницу сопоставлений LDAP.
func (h *UsersHandler) ListLDAPMappings(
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

	//nolint:gosec // ParsePage ограничивает limit диапазоном 1..200.
	items, total, err := h.admin.ListLDAPMappings(
		r.Context(),
		int32(page.Limit),
		int64(page.Offset),
	)
	if err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			ldapMappingResource,
			"list LDAP mappings",
			"",
			err,
		)

		return
	}

	h.writeLDAPMappingJSON(
		w,
		r,
		http.StatusOK,
		httplib.NewList(items, int(total)),
	)
}

// GetLDAPMapping возвращает правило и ETag.
func (h *UsersHandler) GetLDAPMapping(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	mapping, err := h.admin.GetLDAPMapping(r.Context(), id)
	if err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			ldapMappingResource,
			"get LDAP mapping",
			id.String(),
			err,
		)

		return
	}

	h.writeLDAPMapping(w, r, http.StatusOK, mapping)
}

// CreateLDAPMapping добавляет сопоставление и возвращает его ETag.
func (h *UsersHandler) CreateLDAPMapping(
	w http.ResponseWriter,
	r *http.Request,
) {
	input, herr := httplib.Decode[auth.LDAPMappingInput](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	mapping, err := h.admin.CreateLDAPMapping(r.Context(), input)
	if err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			ldapMappingResource,
			"create LDAP mapping",
			"",
			err,
		)

		return
	}

	h.writeLDAPMapping(w, r, http.StatusCreated, mapping)
}

// UpdateLDAPMapping полностью заменяет сопоставление под If-Match.
func (h *UsersHandler) UpdateLDAPMapping(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	revision, herr := httplib.ParseIfMatch(r, ldapMappingResource, id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	input, herr := httplib.Decode[auth.LDAPMappingInput](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	mapping, err := h.admin.UpdateLDAPMapping(r.Context(), id, revision, input)
	if err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			ldapMappingResource,
			"update LDAP mapping",
			id.String(),
			err,
		)

		return
	}

	h.writeLDAPMapping(w, r, http.StatusOK, mapping)
}

// DeleteLDAPMapping удаляет сопоставление под If-Match.
func (h *UsersHandler) DeleteLDAPMapping(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	revision, herr := httplib.ParseIfMatch(r, ldapMappingResource, id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if err := h.admin.DeleteLDAPMapping(r.Context(), id, revision); err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			ldapMappingResource,
			"delete LDAP mapping",
			id.String(),
			err,
		)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// PreviewLDAPMapping возвращает вычисленные права для групп пользователя AD.
func (h *UsersHandler) PreviewLDAPMapping(
	w http.ResponseWriter,
	r *http.Request,
) {
	input, herr := httplib.Decode[dto.LDAPResolveRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	preview, err := h.admin.PreviewLDAPMapping(r.Context(), input.Login)
	if err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			ldapMappingResource,
			"preview LDAP mapping",
			"",
			err,
		)

		return
	}

	h.writeLDAPMappingJSON(w, r, http.StatusOK, preview)
}

// writeLDAPMapping добавляет ETag к ответу с сопоставлением.
func (h *UsersHandler) writeLDAPMapping(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	mapping auth.LDAPMapping,
) {
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(ldapMappingResource, mapping.ID.String(), mapping.Revision))
	h.writeLDAPMappingJSON(w, r, status, mapping)
}

// writeLDAPMappingJSON отправляет JSON-ответ маршрута сопоставлений.
func (h *UsersHandler) writeLDAPMappingJSON(
	w http.ResponseWriter,
	r *http.Request,
	status int,
	body any,
) {
	if err := httplib.RespondJSON(w, status, body); err != nil {
		h.log.WarnContext(
			r.Context(),
			"write LDAP mappings response",
			slog.Any("error", err),
		)
	}
}
