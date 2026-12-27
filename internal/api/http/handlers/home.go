package handlers

import (
	"context"
	"net/http"
	"regexp"

	"prism/internal/api/http/dto"
	"prism/internal/dsl"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

var homeNodeID = regexp.MustCompile(dsl.NodeIDPattern)

type homeInputKey struct{}

type homeInput struct {
	id       uuid.UUID
	ReportID string               `json:"report_id"`
	NodeID   dto.RunValue[string] `json:"node_id"`
	Pinned   dto.RunValue[bool]   `json:"pinned"`
}

// Home возвращает персональные ссылки текущей учётки.
func (h *ReportsHandler) Home(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	home, err := h.reader.Home(r.Context(), p)
	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, home, "write home")
}

// DecodeHomeInput проверяет тело команды до аутентификации.
func DecodeHomeInput(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			in := decodeReportActionBody[homeInput](w, r, maxBody)
			if in == nil {
				return
			}

			id, err := uuid.Parse(in.ReportID)
			if err != nil || len(in.ReportID) != 36 ||
				in.NodeID.IsSet() &&
					!homeNodeID.MatchString(in.NodeID.Value()) ||
				in.Pinned.IsSet() != (r.Method == http.MethodPut) {
				invalidReportBody(w, r, "Invalid report_id, node_id or pinned")

				return
			}

			in.id = id

			ctx := context.WithValue(r.Context(), homeInputKey{}, in)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// UpdateHome записывает визит (POST) или задаёт состояние закрепления (PUT).
func (h *ReportsHandler) UpdateHome(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	in, ok := r.Context().Value(homeInputKey{}).(*homeInput)
	if !ok {
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	var err error

	if in.Pinned.IsSet() {
		err = h.reader.SetPin(
			r.Context(),
			p,
			in.id,
			in.NodeID.Value(),
			in.Pinned.Value(),
		)
	} else {
		err = h.reader.Visit(r.Context(), p, in.id, in.NodeID.Value())
	}

	if err != nil {
		h.writeReadError(w, r, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
