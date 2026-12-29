package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/exploration"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// ExplorationSessions открывает, возобновляет и завершает сессии текущей учётной записи.
func ExplorationSessions(
	sessions *exploration.Sessions,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			httplib.ErrUnauthorized.WriteCtx(w, r)

			return
		}

		if r.URL.RawQuery != "" || r.ContentLength != 0 {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		var (
			id  uuid.UUID
			err error
		)

		status := http.StatusCreated

		if r.PathValue(common.PathSessionID) == "" {
			id, err = sessions.Create(r.Context(), actor.AccountID)
		} else {
			id, ok = common.PathUUID(w, r, common.PathSessionID)
			if !ok {
				return
			}

			if r.Method == http.MethodDelete {
				status = http.StatusNoContent
				err = sessions.End(actor.AccountID, id)
			} else {
				status = http.StatusOK
				err = sessions.Resume(actor.AccountID, id)
			}
		}

		switch {
		case errors.Is(err, exploration.ErrNotFound):
			httplib.ErrNotFound.WriteCtx(w, r)
		case errors.Is(err, exploration.ErrLimit):
			httperrors.RateLimited().WriteCtx(w, r)
		case err != nil:
			writeSvcErr(
				w,
				r,
				log,
				"exploration_session",
				"exploration session",
				id.String(),
				err,
			)

		case status == http.StatusNoContent:
			w.WriteHeader(status)
		default:
			respondJSON(
				w,
				r,
				log,
				status,
				struct {
					ID uuid.UUID `json:"id"`
				}{ID: id},
				"write exploration session",
			)
		}
	}
}
