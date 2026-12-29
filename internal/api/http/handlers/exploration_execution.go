package handlers

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"path"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/exploration"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/pkg/secret"
	"prism/internal/service"
	"prism/internal/store"

	"github.com/google/uuid"
)

// ExecuteExploration загружает таблицу в сессию текущей учётной записи.
func ExecuteExploration(
	sessions *exploration.Sessions,
	history exploration.History,
	storage exploration.Storage,
	sources connection.Provider,
	cipher *secret.Cipher,
	datasets *service.DatasetManager,
	dashboards *service.DashboardManager,
	artifacts *artifact.Store,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	runs := store.NewRunStore(history.Pool, history.RunRetention)

	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := principal(w, r)
		if !ok {
			return
		}

		id, ok := common.PathUUID(w, r, common.PathSessionID)
		if !ok {
			return
		}

		var (
			req   exploration.SQLRequest
			raw   jsontext.Value
			valid bool
		)

		if path.Base(r.Pattern) == "sql" {
			input, decoded := decodeExploration[struct {
				Kind          connection.Kind `json:"kind"`
				Connection    jsontext.Value  `json:"connection"`
				SQL           string          `json:"sql"`
				Params        jsontext.Value  `json:"params"`
				ExplorationID jsontext.Value  `json:"exploration_id"`
			}](w, r, maxBody)
			if !decoded {
				return
			}

			req.Kind, req.SQL = input.Kind, input.SQL
			raw = input.ExplorationID
			req.Params, valid = decodeStringParams(input.Params)
			valid = valid &&
				(input.Connection == nil || (input.Connection.Kind() == '"' && json.Unmarshal(input.Connection, &req.Connection) == nil && req.Connection != "")) &&
				req.ValidSQL()
		} else {
			input, decoded := decodeExploration[jsontext.Value](w, r, maxBody)
			if !decoded {
				return
			}

			req, raw, valid = explorationTable(
				input,
				datasets,
				dashboards,
				runs,
				artifacts,
				actor,
			)
			req.Cipher = cipher
		}

		if r.URL.RawQuery != "" || !valid {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		if raw != nil {
			var item uuid.UUID

			if raw.Kind() != '"' || json.Unmarshal(raw, &item) != nil {
				httplib.ErrBadRequest.WriteCtx(w, r)

				return
			}

			req.ExplorationID = &item

			if err := storage.CheckExecute(
				r.Context(),
				actor.AccountID,
				item,
			); err != nil {
				explorationError(err).WriteCtx(w, r)

				return
			}
		}

		result, err := sessions.Execute(
			r.Context(),
			actor.AccountID,
			id,
			req,
			history,
			sources,
		)
		_, invalidParams := errors.AsType[*auth.ValidationError](err)

		switch {
		case errors.Is(err, exploration.ErrNotFound),
			errors.Is(err, connection.ErrNotFound),
			errors.Is(err, models.ErrNotFound):
			httplib.ErrNotFound.WriteCtx(w, r)
		case errors.Is(err, artifact.ErrExpired):
			writeArtifactExpired(w, r)
		case errors.Is(err, artifact.ErrUnavailable):
			httplib.NewHTTPError(http.StatusGone, "result_unavailable", "Artifact file is unavailable").
				WriteCtx(w, r)

		case errors.Is(err, exploration.ErrInvalidSQL), invalidParams:
			httplib.ErrBadRequest.WriteCtx(w, r)
		case errors.Is(err, exploration.ErrLimit):
			httperrors.RateLimited().WriteCtx(w, r)
		case err != nil:
			httplib.NewHTTPError(
				http.StatusServiceUnavailable,
				"executor_unavailable",
				"Exploration execution unavailable",
			).WriteCtx(w, r)

		default:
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

func decodeStringParams(raw jsontext.Value) (map[string]string, bool) {
	if raw == nil {
		return nil, true
	}

	var params map[string]*string

	if raw.Kind() != '{' || json.Unmarshal(raw, &params) != nil {
		return nil, false
	}

	values := make(map[string]string, len(params))
	for k, v := range params {
		if v == nil {
			return nil, false
		}

		values[k] = *v
	}

	return values, true
}
