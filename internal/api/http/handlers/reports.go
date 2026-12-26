package handlers

import (
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

// ReportsHandler обслуживает чтение и запись отчётов в личном кабинете.
type ReportsHandler struct {
	reader    *service.ReportReader
	writer    *service.ReportWriter
	artifacts *artifact.Store
	log       *slog.Logger
}

// NewReportsHandler создаёт HTTP-обработчик отчётов ЛК.
func NewReportsHandler(
	reader *service.ReportReader,
	writer *service.ReportWriter,
	artifacts *artifact.Store,
	log *slog.Logger,
) *ReportsHandler {
	return &ReportsHandler{
		reader:    reader,
		writer:    writer,
		artifacts: artifacts,
		log:       log,
	}
}

// List возвращает страницу видимых отчётов в проекции для роли.
func (h *ReportsHandler) List(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	filter, queryErr := reportListFilter(r)
	if queryErr != nil {
		queryErr.WriteCtx(w, r)

		return
	}

	rows, total, err := h.reader.List(r.Context(), p, filter)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	items := make([]any, 0, len(rows))
	privileged := auth.IsEditorOrAdmin(p)

	for _, row := range rows {
		if privileged {
			items = append(items, dto.ReportListFullFrom(row))
		} else {
			items = append(items, dto.ReportListViewer{
				Actions: auth.NewObjectActions(
					row.Mask,
					row.IsManager,
				),
				GroupNames:    row.GroupNames,
				GroupsPartial: row.GroupsPartial,
				ID: uuid.UUID(
					row.ID.Bytes,
				),
				Name:       row.Name,
				Title:      row.Title,
				UsesPeriod: row.UsesPeriod,
				Active:     row.Active,
			})
		}
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, total),
		"write report list",
	)
}

// Get возвращает видимый отчёт в полной или безопасной проекции.
func (h *ReportsHandler) Get(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	row, err := h.reader.Get(r.Context(), p, id)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	if auth.IsEditorOrAdmin(p) && row.Mask&5 == 5 {
		w.Header().
			Set(httplib.HeaderETag, httplib.ETag("report", id.String(), row.Revision))
		respondJSON(
			w,
			r,
			h.log,
			http.StatusOK,
			dto.ReportFullFrom(row),
			"write report",
		)

		return
	}

	detail, err := dto.ReportViewerFrom(row)
	if err != nil {
		h.log.ErrorContext(r.Context(), "invalid stored report DSL")
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, detail, "write report")
}

func (h *ReportsHandler) writeReadError(
	w http.ResponseWriter,
	r *http.Request,
	err error,
) {
	if response, ok := httperrors.FromDomain(err); ok {
		response.WriteCtx(w, r)

		return
	}

	h.log.ErrorContext(r.Context(), "read reports failed")
	httplib.ErrInternal.WriteCtx(w, r)
}

func reportListFilter(
	r *http.Request,
) (service.ReportListFilter, *httplib.HTTPError) {
	query, parseErr := url.ParseQuery(r.URL.RawQuery)
	if parseErr != nil {
		return service.ReportListFilter{}, invalidReportFilter(
			"invalid query encoding",
		)
	}

	page, pageErr := httplib.ParsePage(r, "active", "archived", "group_id")
	if pageErr != nil {
		return service.ReportListFilter{}, pageErr
	}

	if !utf8.ValidString(page.Q) || strings.ContainsRune(page.Q, 0) {
		return service.ReportListFilter{}, invalidReportFilter(
			"invalid search text",
		)
	}

	active, err := reportBoolFilter(query, "active")
	if err != nil {
		return service.ReportListFilter{}, err
	}

	archived, err := reportBoolFilter(query, "archived")
	if err != nil {
		return service.ReportListFilter{}, err
	}

	//nolint:gosec // ParsePage ограничивает limit диапазоном 1–200.
	limit := int32(page.Limit)
	filter := service.ReportListFilter{
		Q:        page.Q,
		Active:   active,
		Archived: archived != nil && *archived,
		Limit:    limit,
		Offset:   int64(page.Offset),
	}

	for _, value := range query["group_id"] {
		id, parseErr := uuid.Parse(value)
		if parseErr != nil {
			return service.ReportListFilter{}, invalidReportFilter(
				"group_id must be a UUID",
			)
		}

		filter.GroupIDs = append(filter.GroupIDs, id)
	}

	return filter, nil
}

func reportBoolFilter(
	query url.Values,
	name string,
) (*bool, *httplib.HTTPError) {
	const trueValue = "true"

	values, ok := query[name]
	if !ok {
		return nil, nil
	}

	if len(values) != 1 || (values[0] != trueValue && values[0] != "false") {
		return nil, invalidReportFilter(
			name + " must be a single true or false value",
		)
	}

	return new(values[0] == trueValue), nil
}

func invalidReportFilter(message string) *httplib.HTTPError {
	return httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", message)
}
