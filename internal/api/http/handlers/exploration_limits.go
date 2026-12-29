package handlers

import (
	"log/slog"
	"net/http"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// ExplorationLimits читает и заменяет все назначения лимитов одной ревизией.
func ExplorationLimits(
	service *auth.ExplorationLimits,
	maxBody int64,
	log *slog.Logger,
) http.HandlerFunc {
	const resource, id = "exploration_limits", "global"

	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			httplib.NewHTTPError(http.StatusBadRequest, "invalid_query", "Unexpected query parameters").
				WriteCtx(w, r)

			return
		}

		var (
			settings auth.LimitSettings
			revision int64
			err      error
		)

		if r.Method == http.MethodPut {
			input, herr := httplib.Decode[auth.LimitSettings](r, maxBody)
			if herr != nil {
				herr.WriteCtx(w, r)

				return
			}

			match, herr := httplib.ParseIfMatch(r, resource, id)
			if herr != nil {
				herr.WriteCtx(w, r)

				return
			}

			settings, revision, err = service.Save(r.Context(), match, input)
		} else {
			settings, revision, err = service.Get(r.Context())
		}

		if err != nil {
			writeSvcErr(w, r, log, resource, "exploration limits", id, err)

			return
		}

		w.Header().Set(httplib.HeaderETag, httplib.ETag(resource, id, revision))
		respondJSON(
			w,
			r,
			log,
			http.StatusOK,
			settings,
			"write exploration limits",
		)
	}
}
