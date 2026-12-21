package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/pkg/httplib"
)

type completionRequest struct {
	Connection string  `json:"connection"`
	Query      *string `json:"query"`
	Cursor     *int    `json:"cursor"`
}

// CompletePostgres дополняет SQL в редакторе без запуска отчёта.
func CompletePostgres(
	sources connection.Provider,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	// Сканер создаёт отдельный токен для каждого знака пунктуации.
	maxBody = min(maxBody, 256<<10)

	return func(w http.ResponseWriter, r *http.Request) {
		input, herr := httplib.Decode[completionRequest](r, maxBody)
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

		entry, err := sources.Get(ctx, connection.Postgres, input.Connection)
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
