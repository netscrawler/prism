package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"prism/internal/api/http/common"
	"prism/internal/auth"
	"prism/internal/exploration"
	"prism/internal/pkg/httplib"

	"github.com/jackc/pgx/v5"
)

// ExplorationHistory возвращает личный журнал или снимок выбранного выполнения.
func ExplorationHistory(
	history exploration.History,
	log *slog.Logger,
) http.HandlerFunc {
	const executionID = "execution_id"

	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		actor, ok := auth.PrincipalFrom(ctx)

		if !ok {
			httplib.ErrUnauthorized.WriteCtx(w, r)

			return
		}

		result := r.PathValue(executionID) != ""
		q, valid := historyQuery(r.URL.RawQuery)

		if !valid || r.ContentLength != 0 || (result && r.URL.RawQuery != "") {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		var (
			body any
			err  error
		)

		if result {
			id, ok := common.PathUUID(w, r, executionID)
			if !ok {
				return
			}

			var data []byte

			data, err = history.Result(ctx, actor.AccountID, id)
			body = json.RawMessage(data)
		} else {
			body, err = history.Search(ctx, actor.AccountID, q)
		}

		switch {
		case errors.Is(err, pgx.ErrNoRows):
			httplib.ErrNotFound.WriteCtx(w, r)
		case err != nil:
			log.ErrorContext(ctx, "read exploration history")
			httplib.ErrInternal.WriteCtx(w, r)

		default:
			respondJSON(
				w,
				r,
				log,
				http.StatusOK,
				body,
				"write exploration history",
			)
		}
	}
}

func historyQuery(raw string) (string, bool) {
	if raw == "" {
		return "", true
	}

	query, err := url.ParseQuery(raw)
	if err != nil || len(query) != 1 || len(query["q"]) != 1 {
		return "", false
	}

	q := query.Get("q")

	return q, utf8.ValidString(q) && !strings.ContainsRune(q, 0) &&
		utf8.RuneCountInString(q) <= 200
}
