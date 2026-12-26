package handlers

import (
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

// GetAccess возвращает текущие назначения и их собственный ETag.
func (h *ScriptsHandler) GetAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	access, err := h.manager.GetAccess(r.Context(), id)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(scriptAccessResource, id.String(), access.Revision))
	respondJSON(w, r, h.log, http.StatusOK, access, "write script access")
}

// SetAccess после передачи не возвращает данные прежнему владельцу.
func (h *ScriptsHandler) SetAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	revision, failure := httplib.ParseIfMatch(
		r,
		scriptAccessResource,
		id.String(),
	)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	input, ok := decodeScriptBody[service.ScriptAssignments](w, r, h.maxBody)
	if !ok {
		return
	}

	if err := h.manager.SetAccess(
		r.Context(),
		id,
		revision,
		input,
	); err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
