package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"prism/internal/api/http/dto"
	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"
)

// CompletePostgres дополняет SQL в редакторе без запуска отчёта.
func (h *EditorContractsHandler) CompletePostgres(
	sources connection.Provider,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	// Сканер создаёт отдельный токен для каждого знака пунктуации.
	maxBody = min(maxBody, 256<<10)

	return func(w http.ResponseWriter, r *http.Request) {
		input, herr := httplib.Decode[dto.PostgresCompletionRequest](r, maxBody)
		if herr != nil {
			// Декодер может включить фрагмент SQL в текст ошибки.
			if herr.Code == http.StatusBadRequest {
				herr = httplib.NewHTTPError(
					herr.Code,
					herr.Kind,
					"Invalid completion request",
				)
			}

			herr.WriteCtx(w, r)

			return
		}

		if strings.TrimSpace(input.Connection) == "" || input.Query == nil ||
			input.Cursor == nil {
			httplib.ValidationFailed("Expected connection, query and cursor").
				WriteCtx(w, r)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)

		defer cancel()

		if err := connection.TouchDraft(ctx, h.queries); err != nil {
			httplib.ErrInternal.WriteCtx(w, r)

			return
		}

		allowed, err := h.queries.CanCompletePostgres(
			ctx,
			sqlcgen.CanCompletePostgresParams{
				Name:  input.Connection,
				Actor: editorActor(r),
			},
		)
		if err == nil && !allowed {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		var entry connection.Entry

		if err == nil {
			err = connection.CheckScope(ctx, h.queries, input.Connection)
		}

		if err == nil {
			entry, err = sources.Get(ctx, connection.Postgres, input.Connection)
		}

		if errors.Is(err, connection.ErrNotFound) {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		var result postgres.Completion

		if err == nil {
			result, err = postgres.Complete(
				ctx,
				entry,
				*input.Query,
				*input.Cursor,
			)
		}

		switch {
		case errors.Is(err, postgres.ErrCursor):
			httplib.ValidationFailed("Invalid cursor position").WriteCtx(w, r)
		case err != nil:
			httplib.NewHTTPError(http.StatusServiceUnavailable, "completion_unavailable", "PostgreSQL completion unavailable").
				WriteCtx(w, r)

		default:
			respondJSON(
				w,
				r,
				log,
				http.StatusOK,
				result,
				"write PostgreSQL completion",
			)
		}
	}
}
