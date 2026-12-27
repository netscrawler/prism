package handlers

import (
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"
)

// ListVersions читает страницу метаданных версий Lua-скрипта.
func (h *ScriptsHandler) ListVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	page, ok := scriptPage(w, r, false)
	if !ok {
		return
	}

	//nolint:gosec // ParsePage ограничивает limit диапазоном 1–200.
	limit := int32(page.Limit)

	rows, total, err := h.manager.ListVersions(
		r.Context(),
		id,
		limit,
		int64(page.Offset),
	)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	items := make([]dto.ScriptVersionMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(items, dto.ScriptVersionMetadata{
			ReportVersionMetadata: dto.VersionMetadata(
				row.Version,
				row.AuthorID,
				row.AuthorLogin,
				row.CreatedAt,
				row.Comment,
			),
			RollbackFrom: row.RollbackFrom,
		})
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write script versions",
	)
}

// GetVersion читает исходный код исторической версии.
func (h *ScriptsHandler) GetVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	version, ok := common.ReadPathVersion(w, r)
	if !ok {
		return
	}

	row, err := h.manager.Version(r.Context(), id, version)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, dto.ScriptVersion{
		ReportVersionMetadata: dto.VersionMetadata(
			row.Version,
			row.AuthorID,
			row.AuthorLogin,
			row.CreatedAt,
			row.Comment,
		),
		RollbackFrom: row.RollbackFrom,
		Code:         row.Code,
	}, "write script version")
}

// DiffVersions возвращает изменение кода между двумя версиями.
func (h *ScriptsHandler) DiffVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	from, to, ok := versionRange(w, r)
	if !ok {
		return
	}

	changes, err := h.manager.Diff(r.Context(), id, from, to)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.JSON{"changes": changes},
		"write script diff",
	)
}

// Rollback сохраняет исторический код как новую версию.
func (h *ScriptsHandler) Rollback(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := scriptMutationTarget(w, r)
	if !ok {
		return
	}

	body, ok := decodeScriptBody[dto.ScriptRollbackRequest](w, r, h.maxBody)
	if !ok {
		return
	}

	if body.Version < 1 {
		common.InvalidVersion().WriteCtx(w, r)

		return
	}

	comment, ok := decodeReportComment(w, r, body.Comment)
	if !ok {
		return
	}

	item, err := h.manager.Rollback(
		r.Context(),
		id,
		revision,
		body.Version,
		comment,
	)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	h.writeScript(w, r, http.StatusOK, item)
}
