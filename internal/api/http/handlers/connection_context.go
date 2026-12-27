package handlers

import (
	"net/http"

	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// ConnectionContext передаёт идентификаторы для проверки области в БД.
// ReportWriter берёт ID из маршрута и сохраняет только идентификатор черновика.
func ConnectionContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scope := connection.Scope{ActorID: actorID(r.Context())}
		for header, target := range map[string]*uuid.UUID{
			"X-Report-ID":    &scope.ReportID,
			"X-Report-Draft": &scope.DraftID,
		} {
			values := r.Header.Values(header)
			if len(values) == 0 {
				continue
			}

			id, err := uuid.Parse(values[0])
			if err != nil || id == uuid.Nil || len(values) != 1 {
				httplib.NewHTTPError(http.StatusBadRequest, "bad_request", "Invalid "+header).
					WriteCtx(w, r)

				return
			}

			*target = id
		}

		next.ServeHTTP(
			w,
			r.WithContext(connection.WithScope(r.Context(), scope)),
		)
	})
}

// KeepDraft продлевает срок до изменения или пробы подключения, независимо от результата.
func (h *ConnectionsHandler) KeepDraft(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if connection.ScopeFrom(r.Context()).DraftID != uuid.Nil &&
			r.Method != http.MethodDelete {
			if err := connection.TouchDraft(
				r.Context(),
				sqlcgen.New(h.service.Pool()),
			); err != nil {
				httplib.ErrInternal.WriteCtx(w, r)

				return
			}
		}

		next.ServeHTTP(w, r)
	})
}
