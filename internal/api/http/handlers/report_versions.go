package handlers

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"net/http"
	"net/url"
	"strconv"

	"support_bot/internal/api/http/dto"
	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type reportVersionMetadata struct {
	Version   int32       `json:"version"`
	Author    updateActor `json:"author"`
	CreatedAt string      `json:"created_at"`
	Comment   *string     `json:"comment"`
}

func versionMetadata(
	version int32,
	authorID pgtype.UUID,
	authorLogin string,
	createdAt pgtype.Timestamptz,
	comment *string,
) reportVersionMetadata {
	return reportVersionMetadata{
		Version:   version,
		Author:    updateActorFrom(authorID, authorLogin),
		CreatedAt: createdAt.Time.UTC().Format(dto.TimeLayout),
		Comment:   comment,
	}
}

type reportVersion struct {
	reportVersionMetadata

	DSL json.RawMessage `json:"dsl"`
}

type reportRollbackInput struct {
	version int32
	comment *string
}

type reportRollbackKey struct{}

// DecodeReportRollback проверяет тело запроса отката до аутентификации.
func DecodeReportRollback(maxBody int64) httplib.Middleware {
	type payload struct {
		Version int32          `json:"version"`
		Comment jsontext.Value `json:"comment"`
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, failure := httplib.Decode[payload](r, maxBody)
			if failure != nil {
				failure.WriteCtx(w, r)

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

			input := reportRollbackInput{
				version: body.Version,
				comment: comment,
			}
			ctx := context.WithValue(r.Context(), reportRollbackKey{}, input)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// CheckReportVersionReadAccess сохраняет 404 для скрытого отчёта.
func (h *ReportsHandler) CheckReportVersionReadAccess(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		if auth.HasPerm(p, auth.PermReportsWrite) ||
			h.checkReportVisible(w, r, p) {
			next.ServeHTTP(w, r)
		}
	})
}

func (h *ReportsHandler) checkReportVisible(
	w http.ResponseWriter,
	r *http.Request,
	p auth.Principal,
) bool {
	id, ok := pathUUID(w, r, "id")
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
	id, ok := pathUUID(w, r, "id")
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
		"write report versions",
	)
}

// GetVersion возвращает снимок запрошенной версии отчёта.
func (h *ReportsHandler) GetVersion(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	version, ok := parseReportVersion(r.PathValue("version"))
	if !ok {
		invalidReportVersion().WriteCtx(w, r)

		return
	}

	row, ok := h.readVersion(w, r, id, version)
	if !ok {
		return
	}

	snapshot := reportVersion{
		reportVersionMetadata: versionMetadata(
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
	id, ok := pathUUID(w, r, "id")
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
	from, fromOK := parseReportVersion(query.Get("from"))
	to, toOK := parseReportVersion(query.Get("to"))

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

func parseReportVersion(s string) (int32, bool) {
	number, err := strconv.ParseInt(s, 10, 32)

	return int32(number), err == nil && number > 0
}

func invalidReportVersion() *httplib.HTTPError {
	return httplib.NewHTTPError(
		http.StatusBadRequest,
		"invalid_version",
		"version must be a positive 32-bit integer",
	)
}
