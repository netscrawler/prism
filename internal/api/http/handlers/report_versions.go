package handlers

import (
	"context"
	"net/http"
	"net/url"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

type reportRollbackInput struct {
	version int32
	comment *string
}

type reportRollbackKey struct{}

// DecodeReportRollback проверяет тело запроса отката до аутентификации.
func DecodeReportRollback(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, failure := httplib.Decode[dto.ReportRollbackRequest](
				r,
				maxBody,
			)
			if failure != nil {
				failure.WriteCtx(w, r)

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

			input := reportRollbackInput{
				version: body.Version,
				comment: comment,
			}
			ctx := context.WithValue(r.Context(), reportRollbackKey{}, input)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// CheckReportVisibility скрывает недоступный отчёт до ролевого отказа.
func (h *ReportsHandler) CheckReportVisibility(
	perm auth.Perm,
) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := principal(w, r)
			if !ok {
				return
			}

			if auth.HasPerm(p, perm) || h.checkReportVisible(w, r, p) {
				next.ServeHTTP(w, r)
			}
		})
	}
}

func (h *ReportsHandler) checkReportVisible(
	w http.ResponseWriter,
	r *http.Request,
	p auth.Principal,
) bool {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return false
	}

	if _, err := h.reader.Get(r.Context(), p, id); err != nil {
		h.writeReadError(w, r, err)

		return false
	}

	return true
}

// ListVersions возвращает страницу метаданных версий отчёта.
func (h *ReportsHandler) ListVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		invalidReportFilter("invalid query encoding").WriteCtx(w, r)

		return
	}

	if query.Has("q") {
		invalidReportFilter(
			"q is not supported for report versions",
		).WriteCtx(w, r)

		return
	}

	page, failure := httplib.ParsePage(r)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	//nolint:gosec // ParsePage ограничивает limit диапазоном 1–200.
	limit := int32(page.Limit)

	rows, total, err := h.reader.ListVersions(
		r.Context(),
		id,
		limit,
		int64(page.Offset),
	)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	items := make([]dto.ReportVersionMetadata, 0, len(rows))
	for _, row := range rows {
		items = append(
			items,
			dto.VersionMetadata(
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
		"write report versions",
	)
}

// GetVersion возвращает снимок запрошенной версии отчёта.
func (h *ReportsHandler) GetVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	version, ok := common.ReadPathVersion(w, r)
	if !ok {
		return
	}

	row, ok := h.readVersion(w, r, id, version)
	if !ok {
		return
	}

	snapshot := dto.ReportVersion{
		ReportVersionMetadata: dto.VersionMetadata(
			row.Version,
			row.AuthorID,
			row.AuthorLogin,
			row.CreatedAt,
			row.Comment,
		),
		DSL: row.Dsl,
	}
	respondJSON(w, r, h.log, http.StatusOK, snapshot, "write report version")
}

// DiffVersions возвращает изменения DSL между двумя версиями отчёта.
func (h *ReportsHandler) DiffVersions(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	from, to, ok := versionRange(w, r)
	if !ok {
		return
	}

	old, ok := h.readVersion(w, r, id, from)
	if !ok {
		return
	}

	current, ok := h.readVersion(w, r, id, to)
	if !ok {
		return
	}

	changes := dsl.Diff(old.Dsl, current.Dsl)
	if changes == nil {
		h.log.ErrorContext(r.Context(), "invalid stored report version")
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.JSON{"changes": changes},
		"write report diff",
	)
}

func (h *ReportsHandler) readVersion(
	w http.ResponseWriter, r *http.Request, id uuid.UUID, version int32,
) (sqlcgen.GetReportVersionRow, bool) {
	row, err := h.reader.Version(r.Context(), id, version)
	if err != nil {
		h.writeReadError(w, r, err)

		return sqlcgen.GetReportVersionRow{}, false
	}

	return row, true
}

// Rollback сохраняет исторический снимок, проверив текущую ревизию и зависимости.
func (h *ReportsHandler) Rollback(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	input, ok := r.Context().Value(reportRollbackKey{}).(reportRollbackInput)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	row, err := h.writer.Rollback(
		r.Context(),
		id,
		revision,
		input.version,
		input.comment,
	)
	h.writeUpdatedReport(w, r, id, row, err)
}

// versionRange читает ровно по одному номеру каждой из сравниваемых версий.
func versionRange(w http.ResponseWriter, r *http.Request) (int32, int32, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	from, fromOK := common.ParseVersion(query.Get("from"))
	to, toOK := common.ParseVersion(query.Get("to"))

	if err != nil || len(query) != 2 || len(query["from"]) != 1 ||
		len(query["to"]) != 1 ||
		!fromOK ||
		!toOK {
		invalidReportFilter(
			"from and to must each specify one positive version number",
		).WriteCtx(w, r)

		return 0, 0, false
	}

	return from, to, true
}
