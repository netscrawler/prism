package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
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
	objectAccess(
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
	objectAccess(
		w,
		r,
		h.writer.Access(),
		common.PathID,
		"secret_access",
		h.maxBody,
		h.log,
	)
}

func objectAccess(
	w http.ResponseWriter,
	r *http.Request,
	manager interface {
		Get(context.Context, uuid.UUID) (service.ObjectAccess, error)
		Set(context.Context, uuid.UUID, int64, service.ObjectAssignments) error
	},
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

		var input service.ObjectAssignments

		if failure == nil {
			input, failure = httplib.Decode[service.ObjectAssignments](r, limit)
		}

		if failure != nil {
			// Для скрытого объекта ошибка доступа важнее формата запроса.
			if _, err = manager.Get(r.Context(), id); err != nil {
				break
			}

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

func (h *SharedEntitiesHandler) Access(
	kind shareddelivery.Kind,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		objectAccess(
			w,
			r,
			service.NewDeliveryAccess(h.store.Pool(), string(kind)),
			common.PathID,
			string(kind)+"_access",
			h.maxBody,
			h.log,
		)
	}
}

func (h *AlertRulesHandler) Access(w http.ResponseWriter, r *http.Request) {
	objectAccess(
		w,
		r,
		service.NewDeliveryAccess(h.store.Pool(), "alert_rule"),
		common.PathID,
		"alert_rule_access",
		h.maxBody,
		h.log,
	)
}
