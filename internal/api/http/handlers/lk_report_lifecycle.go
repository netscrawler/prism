package handlers

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"path"
	"strconv"

	"support_bot/internal/pkg/httplib"

	"github.com/google/uuid"
)

type reportLifecycleKey struct{}

type reportLifecycleInput struct {
	name    string
	comment *string
	all     bool
	groups  []uuid.UUID
	confirm bool
}

type reportCopyBody struct {
	Name    *string        `json:"name"`
	Comment jsontext.Value `json:"comment"`
}

type reportAccessBody struct {
	All    *bool        `json:"all"`
	Groups []*uuid.UUID `json:"groups"`
}

type reportDeleteBody struct {
	Confirm bool `json:"confirm"`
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
	case "report.copy":
		body := decodeReportActionBody[reportCopyBody](w, r, maxBody)
		if body == nil {
			return in, false
		}

		if body.Name == nil {
			invalidReportBody(w, r, "name is required")

			return in, false
		}

		comment, ok := decodeReportComment(w, r, body.Comment)

		in.name, in.comment = *body.Name, comment

		return in, ok

	case "report.access":
		body := decodeReportActionBody[reportAccessBody](w, r, maxBody)
		if body == nil {
			return in, false
		}

		if body.All == nil || body.Groups == nil {
			invalidReportBody(w, r, "all and groups are required")

			return in, false
		}

		in.all = *body.All
		in.groups = make([]uuid.UUID, len(body.Groups))

		for i, group := range body.Groups {
			if group == nil {
				invalidReportBody(w, r, "groups must contain UUIDs")

				return in, false
			}

			in.groups[i] = *group
		}

	case reportDeleteAction:
		body := decodeReportActionBody[reportDeleteBody](w, r, maxBody)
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
		Set("X-Scheduler-Desired-Revision", strconv.FormatInt(status.DesiredRevision, 10))
	w.Header().
		Set("X-Scheduler-Applied-Revision", strconv.FormatInt(status.AppliedRevision, 10))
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

	row, err := h.writer.Copy(r.Context(), id, revision, in.name, in.comment)
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	h.writeCreatedReport(w, r, path.Dir(path.Dir(r.URL.Path)), row)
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

	row, err := h.writer.SetAccess(r.Context(), id, revision, in.all, in.groups)
	h.writeUpdatedReport(w, r, id, row, err)
}
