package handlers

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
)

const (
	reportObjectType   = "report"
	reportDeleteAction = "report.delete"
)

type reportWriteKey struct{}

// DecodeReportWrite проверяет синтаксис тела и его размер до аутентификации.
func DecodeReportWrite(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, failure := httplib.Decode[dto.ReportWriteRequest](r, maxBody)
			if failure != nil {
				failure.WriteCtx(w, r)

				return
			}

			comment, ok := decodeReportComment(w, r, body.Comment)
			if !ok {
				return
			}

			input := service.ReportInput{DSL: body.DSL, Comment: comment}
			ctx := context.WithValue(r.Context(), reportWriteKey{}, input)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func decodeReportComment(
	w http.ResponseWriter,
	r *http.Request,
	raw jsontext.Value,
) (*string, bool) {
	if len(raw) == 0 {
		return nil, true
	}

	var comment string

	if raw.Kind() != '"' || json.Unmarshal(raw, &comment) != nil {
		httplib.NewHTTPError(http.StatusBadRequest, "invalid_json", "comment must be a string").
			WriteCtx(w, r)

		return nil, false
	}

	return &comment, true
}

// CheckReportWriteAccess сохраняет 404 для скрытого отчёта до проверки права записи.
func (h *ReportsHandler) CheckReportWriteAccess(
	next http.Handler,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := principal(w, r)
		if !ok {
			return
		}

		action := reportWriteAction(r)
		perm := auth.PermReportsWrite

		if action == "report.restore" || action == reportDeleteAction {
			perm = auth.PermReportsManage
		}

		if auth.HasPerm(p, perm) {
			next.ServeHTTP(w, r)

			return
		}

		denied := h.writer.AuditDenied(r.Context(), action)

		if r.PathValue(common.PathID) != "" && !h.checkReportVisible(w, r, p) {
			return
		}

		h.writeReportError(w, r, uuid.Nil, denied)
	})
}

func reportWriteAction(r *http.Request) string {
	switch {
	case r.Method == http.MethodDelete:
		return reportDeleteAction
	case strings.HasSuffix(r.Pattern, "/access"):
		return "report.access"
	case strings.HasSuffix(r.Pattern, "/datasets"):
		return datasetCreateAction
	case r.Method == http.MethodPut,
		strings.HasSuffix(r.Pattern, "/extract-dataset"):
		return "report.update"
	case strings.HasSuffix(r.Pattern, "/archive"):
		return "report.archive"
	case strings.HasSuffix(r.Pattern, "/restore"):
		return "report.restore"
	case strings.HasSuffix(r.Pattern, "/copy"):
		return "report.copy"
	case strings.HasSuffix(r.Pattern, "/rollback"):
		return "report.rollback"
	case strings.HasSuffix(r.Pattern, "/validate"):
		return "report.validate"
	default:
		return "report.create"
	}
}

func reportInput(r *http.Request) service.ReportInput {
	input, ok := r.Context().Value(reportWriteKey{}).(service.ReportInput)
	if !ok {
		return service.ReportInput{}
	}

	return input
}

// Create сохраняет новый отчёт.
func (h *ReportsHandler) Create(w http.ResponseWriter, r *http.Request) {
	row, err := h.writer.Create(r.Context(), reportInput(r))
	if err != nil {
		h.writeReportError(w, r, uuid.Nil, err)

		return
	}

	h.writeCreatedReport(w, r, r.URL.Path, row)
}

func (h *ReportsHandler) writeCreatedReport(
	w http.ResponseWriter,
	r *http.Request,
	reportListPath string,
	row sqlcgen.GetReportRow,
) {
	id := uuid.UUID(row.ID.Bytes).String()
	w.Header().Set(httplib.Location, reportListPath+"/"+id)
	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(reportObjectType, id, row.Revision))
	respondJSON(
		w,
		r,
		h.log,
		http.StatusCreated,
		dto.ReportFullFrom(row),
		"write created report",
	)
}

// Update полностью заменяет DSL при совпадении If-Match.
func (h *ReportsHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	row, err := h.writer.Update(r.Context(), id, revision, reportInput(r))
	h.writeUpdatedReport(w, r, id, row, err)
}

func reportWriteTarget(
	w http.ResponseWriter,
	r *http.Request,
) (uuid.UUID, int64, bool) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return uuid.Nil, 0, false
	}

	revision, failure := httplib.ParseIfMatch(r, reportObjectType, id.String())
	if failure != nil {
		failure.WriteCtx(w, r)

		return uuid.Nil, 0, false
	}

	return id, revision, true
}

func (h *ReportsHandler) writeUpdatedReport(
	w http.ResponseWriter,
	r *http.Request,
	id uuid.UUID,
	row sqlcgen.GetReportRow,
	err error,
) {
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(reportObjectType, id.String(), row.Revision))
	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		dto.ReportFullFrom(row),
		"write updated report",
	)
}

// Validate проверяет DSL нового или существующего отчёта без сохранения.
func (h *ReportsHandler) Validate(w http.ResponseWriter, r *http.Request) {
	input := reportInput(r)

	var err error

	if r.PathValue(common.PathID) == "" {
		err = h.writer.ValidateCreate(r.Context(), input)
	} else {
		id, ok := common.PathUUID(w, r, common.PathID)
		if !ok {
			return
		}

		err = h.writer.ValidateUpdate(r.Context(), id, input)
	}

	if err != nil {
		h.writeReportError(w, r, uuid.Nil, err)

		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		dsl.NewValidationResult(nil),
		"write report validation",
	)
}

func (h *ReportsHandler) writeReportError(
	w http.ResponseWriter,
	r *http.Request,
	id uuid.UUID,
	err error,
) {
	if validation, ok := errors.AsType[*service.ReportValidationError](
		err,
	); ok {
		fields := make([]httplib.FieldError, 0, len(validation.Result.Fields))
		for _, field := range validation.Result.Fields {
			fields = append(
				fields,
				httplib.FieldError{
					Path:    new(field.Path),
					Code:    field.Code,
					Message: field.Message,
				},
			)
		}

		response := httplib.ValidationError(fields)

		response.Truncated = validation.Result.Truncated
		response.WriteCtx(w, r)

		return
	}

	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		httplib.VersionConflict(reportObjectType, id.String(), conflict.Current).
			WriteCtx(w, r)

		return
	}

	if errors.Is(err, models.ErrAlreadyExist) {
		httplib.NewHTTPError(http.StatusConflict, "report_name_conflict", "Report name is already in use").
			WriteCtx(w, r)

		return
	}

	if errors.Is(err, service.ErrReportArchived) {
		httplib.NewHTTPError(http.StatusConflict, "report_archived", "Report is archived").
			WriteCtx(w, r)

		return
	}

	if errors.Is(err, service.ErrReportNotArchived) {
		httplib.NewHTTPError(http.StatusConflict, "report_not_archived", "Report is not archived").
			WriteCtx(w, r)

		return
	}

	if errors.Is(err, service.ErrReportRunInProgress) {
		httplib.NewHTTPError(http.StatusConflict, "run_in_progress", "Report has unfinished runs").
			WriteCtx(w, r)

		return
	}

	if response, ok := httperrors.FromDomain(err); ok {
		response.WriteCtx(w, r)

		return
	}

	h.log.ErrorContext(r.Context(), "write report failed")
	httplib.ErrInternal.WriteCtx(w, r)
}
