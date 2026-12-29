package handlers

import (
	"context"
	"net/http"
	"path"
	"strconv"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

type reportLifecycleKey struct{}

type reportLifecycleInput struct {
	datasetCopy  *service.DatasetCopy
	extraction   *service.DatasetExtraction
	replacements map[string]string
	name         string
	comment      *string
	access       service.ObjectAssignments
	confirm      bool
}

// DecodeReportLifecycle проверяет тело операции и ограничивает его размер.
func DecodeReportLifecycle(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			in, ok := decodeReportLifecycle(w, r, maxBody)
			if !ok {
				return
			}

			ctx := context.WithValue(r.Context(), reportLifecycleKey{}, in)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func decodeReportLifecycle(
	w http.ResponseWriter,
	r *http.Request,
	maxBody int64,
) (reportLifecycleInput, bool) {
	var in reportLifecycleInput

	switch reportWriteAction(r) {
	case datasetCreateAction:
		in.datasetCopy = decodeReportActionBody[service.DatasetCopy](
			w,
			r,
			maxBody,
		)

		return in, in.datasetCopy != nil

	case "report.update":
		in.extraction = decodeReportActionBody[service.DatasetExtraction](
			w,
			r,
			maxBody,
		)

		return in, in.extraction != nil

	case "report.copy":
		body := decodeReportActionBody[dto.ReportCopyRequest](w, r, maxBody)
		if body == nil {
			return in, false
		}

		if body.Name == nil {
			invalidReportBody(w, r, "name is required")

			return in, false
		}

		comment, ok := decodeReportComment(w, r, body.Comment)

		in.replacements = body.Replacements
		in.name, in.comment = *body.Name, comment

		return in, ok

	case "report.access":
		body := decodeReportActionBody[service.ObjectAssignments](w, r, maxBody)
		if body == nil {
			return in, false
		}

		in.access = *body

	case reportDeleteAction:
		body := decodeReportActionBody[dto.ReportDeleteRequest](w, r, maxBody)
		if body == nil {
			return in, false
		}

		in.confirm = body.Confirm

	default:
		return in, decodeReportActionBody[struct{}](w, r, maxBody) != nil
	}

	return in, true
}

func decodeReportActionBody[T any](
	w http.ResponseWriter,
	r *http.Request,
	maxBody int64,
) *T {
	body, failure := httplib.Decode[*T](r, maxBody)
	if failure != nil {
		failure.WriteCtx(w, r)

		return nil
	}

	if body == nil {
		invalidReportBody(w, r, "request body must be an object")
	}

	return body
}

func invalidReportBody(w http.ResponseWriter, r *http.Request, message string) {
	httplib.NewHTTPError(http.StatusBadRequest, "invalid_json", message).
		WriteCtx(w, r)
}

// Archive переносит отчёт в архив.
func (h *ReportsHandler) Archive(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	row, err := h.writer.Archive(r.Context(), id, revision)
	h.writeUpdatedReport(w, r, id, row, err)
}

// Restore возвращает отчёт из архива.
func (h *ReportsHandler) Restore(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	row, err := h.writer.Restore(r.Context(), id, revision)
	h.writeUpdatedReport(w, r, id, row, err)
}

// Delete окончательно удаляет отчёт из архива.
func (h *ReportsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	in, ok := r.Context().Value(reportLifecycleKey{}).(reportLifecycleInput)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	status, err := h.writer.Delete(r.Context(), id, revision, in.confirm)
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	w.Header().
		Set(httplib.XSchedulerDesiredRevision, strconv.FormatInt(status.DesiredRevision, 10))
	w.Header().
		Set(httplib.XSchedulerAppliedRevision, strconv.FormatInt(status.AppliedRevision, 10))
	w.WriteHeader(http.StatusNoContent)
}

// Copy создаёт закрытую выключенную копию.
func (h *ReportsHandler) Copy(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	in, ok := r.Context().Value(reportLifecycleKey{}).(reportLifecycleInput)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	row, err := h.writer.Copy(
		r.Context(),
		id,
		revision,
		in.name,
		in.comment,
		in.replacements,
	)
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	h.writeCreatedReport(w, r, path.Dir(path.Dir(r.URL.Path)), row)
}

// CopyDataset создаёт личный черновик из узлов отчёта.
func (h *ReportsHandler) CopyDataset(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	in, ok := r.Context().Value(reportLifecycleKey{}).(reportLifecycleInput)
	if !ok || in.datasetCopy == nil {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	created, err := h.writer.CopyDataset(
		r.Context(),
		id,
		revision,
		*in.datasetCopy,
	)
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	setDatasetETag(w, created, 1)
	respondJSON(
		w,
		r,
		h.log,
		http.StatusCreated,
		httplib.JSON{"id": created},
		"copy dataset",
	)
}

// ExtractDataset заменяет узлы отчёта источниками опубликованного набора.
func (h *ReportsHandler) ExtractDataset(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	in, ok := r.Context().Value(reportLifecycleKey{}).(reportLifecycleInput)
	if !ok || in.extraction == nil {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	row, err := h.writer.ExtractDataset(
		r.Context(),
		id,
		revision,
		*in.extraction,
	)
	h.writeUpdatedReport(w, r, id, row, err)
}

// SetAccess заменяет назначение доступа к отчёту.
func (h *ReportsHandler) SetAccess(w http.ResponseWriter, r *http.Request) {
	id, revision, ok := reportWriteTarget(w, r)
	if !ok {
		return
	}

	in, ok := r.Context().Value(reportLifecycleKey{}).(reportLifecycleInput)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if err := h.writer.SetAccess(
		r.Context(),
		id,
		revision,
		in.access,
	); err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// GetAccess возвращает назначения с ревизией отчёта.
func (h *ReportsHandler) GetAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	access, err := h.reader.GetAccess(r.Context(), id)
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(reportObjectType, id.String(), access.Revision))
	respondJSON(w, r, h.log, http.StatusOK, access, "write report access")
}
