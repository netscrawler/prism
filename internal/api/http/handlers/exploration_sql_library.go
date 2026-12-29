package handlers

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"

	"prism/internal/exploration"
	"prism/internal/pkg/httplib"
)

func (h *ExplorationsHandler) SQLLibrary(
	w http.ResponseWriter,
	r *http.Request,
) {
	actor, ok := principal(w, r)
	if !ok {
		return
	}

	if r.URL.RawQuery != "" || r.ContentLength != 0 {
		httplib.ErrBadRequest.WriteCtx(w, r)

		return
	}

	entries, err := h.store.SQLLibrary(r.Context(), actor.AccountID)
	if err != nil {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, entries, "write SQL library")
}

func (h *ExplorationsHandler) SaveSQL(maxBody int64) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor, ok := principal(w, r)
		if !ok {
			return
		}

		input, ok := decodeExploration[struct {
			Name       string         `json:"name"`
			Type       string         `json:"type"`
			SQL        string         `json:"sql"`
			Kind       jsontext.Value `json:"kind"`
			Connection jsontext.Value `json:"connection"`
			Params     jsontext.Value `json:"params"`
		}](w, r, maxBody)
		if !ok {
			return
		}

		entry := exploration.SQLEntry{
			Name: input.Name,
			Type: input.Type,
			SQL:  input.SQL,
		}

		entry.Params, ok = decodeStringParams(input.Params)
		if !ok || r.URL.RawQuery != "" ||
			(input.Kind != nil && (json.Unmarshal(input.Kind, &entry.Kind) != nil || entry.Kind == "")) ||
			(input.Connection != nil && (json.Unmarshal(input.Connection, &entry.Connection) != nil || entry.Connection == "")) {
			httplib.ErrBadRequest.WriteCtx(w, r)

			return
		}

		data, err := h.store.SaveSQL(r.Context(), actor.AccountID, entry)

		switch {
		case errors.Is(err, exploration.ErrInvalidSQL):
			httplib.ErrBadRequest.WriteCtx(w, r)
		case err != nil:
			httplib.ErrInternal.WriteCtx(w, r)
		default:
			respondJSON(
				w,
				r,
				h.log,
				http.StatusCreated,
				data,
				"write saved SQL",
			)
		}
	}
}
