package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	httperrors "prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/exploration"
	"prism/internal/export/table"
	"prism/internal/pkg/httplib"
)

// ExecuteExploration загружает таблицу в сессию текущей учётной записи.
func ExecuteExploration(
	sessions *exploration.Sessions,
	queries *sqlcgen.Queries,
	sources connection.Provider,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := auth.PrincipalFrom(r.Context())
		if !ok {
			httplib.ErrUnauthorized.WriteCtx(w, r)

			return
		}

		id, ok := common.PathUUID(w, r, common.PathSessionID)
		if !ok {
			return
		}

		input, herr := httplib.Decode[exploration.TableRequest](r, maxBody)
		if herr != nil && herr.Code != http.StatusBadRequest {
			herr.WriteCtx(w, r)

			return
		}

		// Ошибка декодирования может содержать фрагмент запроса.
		if herr != nil || r.URL.RawQuery != "" || !input.Valid() {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		read := func(ctx context.Context, rows int64) (*table.Table, error) {
			return input.Read(ctx, actor.AccountID, queries, sources, rows)
		}

		name, data, err := sessions.Execute(
			r.Context(),
			actor.AccountID,
			id,
			read,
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
