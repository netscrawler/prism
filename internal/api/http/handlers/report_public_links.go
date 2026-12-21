package handlers

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"time"

	"prism/internal/pkg/httplib"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type publicLinkInputKey struct{}

type publicLinkInput struct {
	Confirm   bool           `json:"confirm"`
	ExpiresAt jsontext.Value `json:"expires_at"`
}

type publicLinkItem struct {
	ID          pgtype.UUID        `json:"id"`
	AuthorID    pgtype.UUID        `json:"author_id"`
	AuthorLogin *string            `json:"author_login"`
	CreatedAt   pgtype.Timestamptz `json:"created_at"`
	ExpiresAt   pgtype.Timestamptz `json:"expires_at"`
	RevokedAt   pgtype.Timestamptz `json:"revoked_at"`
	Status      string             `json:"status"`
}

// DecodePublicLinkInput проверяет тело запроса создания ссылки до аутентификации.
func DecodePublicLinkInput(maxBody int64) httplib.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body := decodeReportActionBody[publicLinkInput](w, r, maxBody)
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
	id, ok := pathUUID(w, r, "id")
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

	items := make([]publicLinkItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, publicLinkItem{
			ID:          row.ID,
			AuthorID:    row.AuthorID,
			AuthorLogin: row.AuthorLogin,
			CreatedAt:   row.CreatedAt,
			ExpiresAt:   row.ExpiresAt,
			RevokedAt:   row.RevokedAt,
			Status:      row.Status,
		})
	}

	respondJSON(w, r, h.log, http.StatusOK, struct {
		Items []publicLinkItem `json:"items"`
	}{Items: items}, "write public links list")
}

// CreatePublicLink возвращает путь с токеном в ответе на создание ссылки.
func (h *ReportsHandler) CreatePublicLink(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := pathUUID(w, r, "id")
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
		type download struct {
			Format string `json:"format"`
			URL    string `json:"url"`
		}

		path := "/api/v1/public/report/" + issued.Token
		downloads := make([]download, 0, len(issued.Outputs))

		for _, output := range issued.Outputs {
			format := string(output.Format)

			downloads = append(
				downloads,
				download{Format: format, URL: path + "?download=" + format},
			)
		}

		respondJSON(w, r, h.log, http.StatusCreated, struct {
			ID        uuid.UUID  `json:"id"`
			URL       string     `json:"url"`
			Downloads []download `json:"downloads"`
		}{ID: issued.ID, URL: path, Downloads: downloads}, "write created public link")
	}
}

// RevokePublicLink отзывает публичную ссылку по идентификатору управления.
func (h *ReportsHandler) RevokePublicLink(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := pathUUID(w, r, "id")
	if !ok {
		return
	}

	if err := h.writer.RevokePublicLink(r.Context(), id); err != nil {
		h.writeReportError(w, r, id, err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
