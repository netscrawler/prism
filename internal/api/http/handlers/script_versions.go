package handlers

import (
	"encoding/json/jsontext"
	"net/http"
	"net/url"

	"support_bot/internal/pkg/httplib"
)

type scriptVersion struct {
	reportVersionMetadata

	Code string `json:"code"`
}

// ListVersions читает страницу метаданных версий Lua-скрипта.
func (h *ScriptsHandler) ListVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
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

	items := make([]reportVersionMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(
			items,
			versionMetadata(
				row.Version,
				row.AuthorID,
				row.AuthorLogin,
				row.CreatedAt,
				row.Comment,
			),
		)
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
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	version, ok := parseReportVersion(r.PathValue("version"))
	if !ok {
		invalidReportVersion().WriteCtx(w, r)

		return
	}

	row, err := h.manager.Version(r.Context(), id, version)
	if err != nil {
		h.scriptError(r, id, err).WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, scriptVersion{
		reportVersionMetadata: versionMetadata(
			row.Version,
			row.AuthorID,
			row.AuthorLogin,
			row.CreatedAt,
			row.Comment,
		),
		Code: row.Code,
	}, "write script version")
}

// DiffVersions возвращает изменение кода между двумя версиями.
func (h *ScriptsHandler) DiffVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	query, err := url.ParseQuery(r.URL.RawQuery)
	from, fromOK := parseReportVersion(query.Get("from"))
	to, toOK := parseReportVersion(query.Get("to"))

	if err != nil || len(query) != 2 || len(query["from"]) != 1 ||
		len(query["to"]) != 1 ||
		!fromOK ||
		!toOK {
		invalidReportFilter(
			"from and to must each specify one positive version number",
		).WriteCtx(w, r)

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
	type payload struct {
		Version int32          `json:"version"`
		Comment jsontext.Value `json:"comment"`
	}

	id, revision, ok := scriptMutationTarget(w, r)
	if !ok {
		return
	}

	body, ok := decodeScriptBody[payload](w, r, h.maxBody)
	if !ok {
		return
	}

	if body.Version < 1 {
		invalidReportVersion().WriteCtx(w, r)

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
