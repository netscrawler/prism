package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"prism/internal/collector/postgres"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/exploration"
	"prism/internal/pkg/httplib"
)

// ExplorationCatalog читает каталог доступного подключения без сессии DuckDB.
func ExplorationCatalog(
	queries *sqlcgen.Queries,
	sources connection.Provider,
	log *slog.Logger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := principal(w, r)
		if !ok {
			return
		}

		query, err := url.ParseQuery(r.URL.RawQuery)
		name := query.Get("connection")

		if err != nil || len(query) != 1 || len(query["connection"]) != 1 ||
			r.ContentLength != 0 ||
			strings.TrimSpace(name) == "" ||
			!utf8.ValidString(name) ||
			strings.ContainsRune(name, 0) {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		entry, err := exploration.PostgresSource(
			ctx,
			actor.AccountID,
			queries,
			sources,
			name,
		)
		if errors.Is(err, connection.ErrNotFound) {
			httplib.ErrNotFound.WriteCtx(w, r)

			return
		}

		var catalog postgres.Catalog

		if err == nil {
			catalog, err = postgres.ReadCatalog(ctx, entry)
		}

		if err != nil {
			httplib.NewHTTPError(http.StatusServiceUnavailable, "executor_unavailable", "PostgreSQL catalog unavailable").
				WriteCtx(w, r)

			return
		}

		respondJSON(
			w,
			r,
			log,
			http.StatusOK,
			catalog,
			"write exploration catalog",
		)
	}
}
