package handlers

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/pkg/httplib"
	"prism/internal/service"
)

type publicLinkInputKey struct{}

// DecodePublicLinkInput проверяет тело запроса создания ссылки до аутентификации.
func DecodePublicLinkInput(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := decodeReportActionBody[dto.PublicLinkRequest](w, r, maxBody)
			if body == nil {
				return
			}

			if !body.Confirm || len(body.ExpiresAt) == 0 {
				invalidReportBody(
					w,
					r,
					"confirm must be true and expires_at is required",
				)

				return
			}

			var expires *time.Time

			if err := json.Unmarshal(body.ExpiresAt, &expires); err != nil {
				invalidReportBody(
					w,
					r,
					"expires_at must be a date-time or null",
				)

				return
			}

			ctx := context.WithValue(r.Context(), publicLinkInputKey{}, expires)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// ListPublicLinks возвращает метаданные публичных ссылок отчёта.
func (h *ReportsHandler) ListPublicLinks(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	p, ok := principal(w, r)
	if !ok {
		return
	}

	rows, err := h.reader.ListPublicLinks(r.Context(), p, id)
	if err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	items := make([]dto.PublicLinkItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, dto.PublicLinkItem{
			ID:          row.ID,
			AuthorID:    row.AuthorID,
			AuthorLogin: row.AuthorLogin,
			CreatedAt:   row.CreatedAt,
			ExpiresAt:   row.ExpiresAt,
			RevokedAt:   row.RevokedAt,
			Status:      row.Status,
		})
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		dto.PublicLinkList{Items: items},
		"write public links list",
	)
}

// CreatePublicLink возвращает путь с токеном в ответе на создание ссылки.
func (h *ReportsHandler) CreatePublicLink(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	expires, decoded := r.Context().Value(publicLinkInputKey{}).(*time.Time)
	if !decoded {
		invalidReportBody(w, r, "invalid public link request")

		return
	}

	issued, err := h.writer.CreatePublicLink(r.Context(), id, expires)
	switch {
	case errors.Is(err, service.ErrPublicLinkInactiveReport):
		httplib.NewHTTPError(http.StatusUnprocessableEntity, "report_inactive", "Report is inactive").
			WriteCtx(w, r)

	case errors.Is(err, service.ErrPublicLinkExpiry):
		httplib.NewHTTPError(http.StatusUnprocessableEntity, "invalid_expiry", "Expiry has passed").
			WriteCtx(w, r)

	case errors.Is(err, service.ErrPublicLinkMissingParameters):
		httplib.NewHTTPError(http.StatusUnprocessableEntity, "param_missing", "Report requires explicit parameters").
			WriteCtx(w, r)

	case err != nil:
		h.writeReportError(w, r, id, err)
	default:
		path := "/api/v1/public/report/" + issued.Token
		downloads := make([]dto.PublicLinkDownload, 0, len(issued.Outputs))

		for _, output := range issued.Outputs {
			format := string(output.Format)

			downloads = append(
				downloads,
				dto.PublicLinkDownload{
					Format: format,
					URL:    path + "?download=" + format,
				},
			)
		}

		respondJSON(
			w,
			r,
			h.log,
			http.StatusCreated,
			dto.CreatedPublicLink{
				ID:        issued.ID,
				URL:       path,
				Downloads: downloads,
			},
			"write created public link",
		)
	}
}

// RevokePublicLink отзывает публичную ссылку по идентификатору управления.
func (h *ReportsHandler) RevokePublicLink(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if err := h.writer.RevokePublicLink(r.Context(), id); err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
