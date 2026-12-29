package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/connection"
	"prism/internal/exploration"
	"prism/internal/models"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ExplorationSessions открывает, возобновляет и завершает сессии текущей учётной записи.
func ExplorationSessions(
	sessions *exploration.Sessions,
	history exploration.History,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := principal(w, r)
		if !ok {
			return
		}

		resume := r.Method == http.MethodPost &&
			r.PathValue(common.PathSessionID) != ""
		export, item, valid := exportQuery(r.URL.RawQuery)

		if r.ContentLength != 0 || (!resume && r.URL.RawQuery != "") || !valid {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		var (
			id  uuid.UUID
			err error
		)

		if r.PathValue(common.PathSessionID) != "" {
			id, ok = common.PathUUID(w, r, common.PathSessionID)
			if !ok {
				return
			}
		}

		status := http.StatusOK

		switch {
		case r.Method == http.MethodDelete:
			status = http.StatusNoContent
			err = sessions.End(actor.AccountID, id)

		case !resume:
			status = http.StatusCreated
			id, err = sessions.Create(r.Context(), actor.AccountID)

		case export:
			err = sessions.CheckExport(
				r.Context(),
				actor.AccountID,
				id,
				history,
				item,
			)

		default:
			err = sessions.Resume(actor.AccountID, id)
		}

		switch {
		case errors.Is(err, exploration.ErrNotFound),
			errors.Is(err, connection.ErrNotFound),
			errors.Is(err, models.ErrNotFound),
			errors.Is(err, pgx.ErrNoRows):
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

func exportQuery(
	raw string,
) (export bool, explorationID *uuid.UUID, valid bool) {
	if raw == "" {
		return false, nil, true
	}

	query, err := url.ParseQuery(raw)
	flag, failure := reportBoolFilter(query, "export")

	if err != nil || failure != nil || flag == nil {
		return false, nil, false
	}

	if len(query) == 1 {
		return *flag, nil, true
	}

	if !*flag || len(query) != 2 || len(query["exploration_id"]) != 1 {
		return false, nil, false
	}

	id, err := uuid.Parse(query.Get("exploration_id"))

	return true, &id, err == nil
}
