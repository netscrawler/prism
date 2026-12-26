package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

func sourceMine(w http.ResponseWriter, r *http.Request) (bool, bool) {
	mine, failure := reportBoolFilter(r.URL.Query(), "mine")
	if failure != nil {
		failure.WriteCtx(w, r)

		return false, false
	}

	return mine != nil && *mine, true
}

func (h *ConnectionsHandler) Access(w http.ResponseWriter, r *http.Request) {
	sourceAccess(
		w,
		r,
		service.ConnectionAccess(h.service.Pool()),
		common.PathConnectionID,
		"connection_access",
		h.maxBody,
		h.log,
	)
}

func (h *SecretsHandler) Access(w http.ResponseWriter, r *http.Request) {
	sourceAccess(
		w,
		r,
		h.writer.Access(),
		common.PathID,
		"secret_access",
		h.maxBody,
		h.log,
	)
}

func sourceAccess(
	w http.ResponseWriter,
	r *http.Request,
	manager service.SourceAccess,
	path, resource string,
	limit int64,
	log *slog.Logger,
) {
	id, ok := common.PathUUID(w, r, path)
	if !ok {
		return
	}

	var err error

	switch r.Method {
	case http.MethodGet:
		var access service.ObjectAccess

		access, err = manager.Get(r.Context(), id)
		if err == nil {
			w.Header().
				Set(httplib.HeaderETag, httplib.ETag(resource, id.String(), access.Revision))
			respondJSON(w, r, log, http.StatusOK, access, "write source access")

			return
		}

	case http.MethodPut:
		revision, failure := httplib.ParseIfMatch(r, resource, id.String())
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		input, failure := httplib.Decode[service.ObjectAssignments](r, limit)
		if failure != nil {
			failure.WriteCtx(w, r)

			return
		}

		err = manager.Set(r.Context(), id, revision, input)
		if err == nil {
			w.WriteHeader(http.StatusNoContent)

			return
		}
	}

	if conflict, ok := errors.AsType[*models.VersionConflictError](err); ok {
		httplib.VersionConflict(resource, id.String(), conflict.Current).
			WriteCtx(w, r)
	} else if failure, known := httperrors.FromDomain(err); known {
		failure.WriteCtx(w, r)
	} else {
		log.ErrorContext(r.Context(), "source access failed")
		httplib.ErrInternal.WriteCtx(w, r)
	}
}
