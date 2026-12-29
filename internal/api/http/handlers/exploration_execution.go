package handlers

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/connection"
	"prism/internal/exploration"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// ExecuteExploration загружает таблицу в сессию текущей учётной записи.
func ExecuteExploration(
	sessions *exploration.Sessions,
	history exploration.History,
	storage exploration.Storage,
	sources connection.Provider,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := principal(w, r)
		if !ok {
			return
		}

		id, ok := common.PathUUID(w, r, common.PathSessionID)
		if !ok {
			return
		}

		input, ok := decodeExploration[struct {
			exploration.TableRequest

			ExplorationID jsontext.Value `json:"exploration_id"`
		}](w, r, maxBody)
		if !ok {
			return
		}

		if r.URL.RawQuery != "" || !input.Valid() {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		if raw := input.ExplorationID; raw != nil {
			var item uuid.UUID

			if raw.Kind() != '"' || json.Unmarshal(raw, &item) != nil {
				httplib.ErrBadRequest.WriteCtx(w, r)

				return
			}

			if err := storage.CheckExecute(
				r.Context(),
				actor.AccountID,
				item,
			); err != nil {
				explorationError(err).WriteCtx(w, r)

				return
			}
		}

		name, data, err := sessions.Execute(
			r.Context(),
			actor.AccountID,
			id,
			input.TableRequest,
			history,
			sources,
		)
		switch {
		case errors.Is(err, exploration.ErrNotFound),
			errors.Is(err, connection.ErrNotFound):
			httplib.ErrNotFound.WriteCtx(w, r)
		case errors.Is(err, exploration.ErrLimit):
			httperrors.RateLimited().WriteCtx(w, r)
		case err != nil:
			httplib.NewHTTPError(
				http.StatusServiceUnavailable,
				"executor_unavailable",
				"Exploration execution unavailable",
			).WriteCtx(w, r)

		default:
			result := struct {
				*table.Table

				Name string `json:"name"`
			}{data, name}

			respondJSON(
				w,
				r,
				log,
				http.StatusOK,
				result,
				"write exploration result",
			)
		}
	}
}
