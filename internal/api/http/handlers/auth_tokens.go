package handlers

import (
	"log/slog"
	"net/http"
	"unicode/utf8"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/errors"
	"prism/internal/pkg/httplib"
)

// Константы задают ограничения и имена, используемые HTTP-обработчиками.
const (
	// maxTokenName ограничивает длину имени API-токена.
	maxTokenName = 100
	// maxTokenTTL ограничивает срок действия API-токена в днях.
	maxTokenTTL = 365
	// defaultTokenTTL задаёт срок действия API-токена по умолчанию в днях.
	defaultTokenTTL = 90
)

// CreateToken выпускает API-токен; значение возвращается только здесь и не логируется.
func (h *AuthHandler) CreateToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	req, herr := httplib.Decode[dto.CreateTokenRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	ttl := defaultTokenTTL
	if req.TTLDays != nil {
		ttl = *req.TTLDays
	}

	var fields []httplib.FieldError

	if n := utf8.RuneCountInString(req.Name); n < 1 || n > maxTokenName {
		fields = append(fields, httplib.FieldError{
			Field: "name", Code: "length",
			Message: "name must be 1 to 100 characters",
		})
	}

	if ttl < 1 || ttl > maxTokenTTL {
		fields = append(fields, httplib.FieldError{
			Field: "ttl_days", Code: "out_of_range",
			Message: "ttl_days must be 1 to 365",
		})
	}

	if len(fields) > 0 {
		httplib.ValidationFailed("request validation failed", fields...).
			WriteCtx(w, r)

		return
	}

	t, err := h.sessions.CreateToken(ctx, p.AccountID, req.Name, ttl)
	if err != nil {
		if herr, ok := httperrors.FromDomain(err); ok {
			herr.WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(ctx, "create api token", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	respondJSON(w, r, h.log, http.StatusCreated, dto.NewCreatedToken(t),
		"write token response")
}

// ListTokens возвращает действующие токены текущей учётки без значений.
func (h *AuthHandler) ListTokens(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	rows, err := h.sessions.ListTokens(ctx, p.AccountID)
	if err != nil {
		h.log.ErrorContext(ctx, "list api tokens", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	items := make([]dto.Token, 0, len(rows))

	for _, row := range rows {
		items = append(items, dto.TokenFrom(row))
	}

	respondJSON(w, r, h.log, http.StatusOK, httplib.NewList(items, len(items)),
		"write tokens response")
}

// RevokeToken отзывает токен текущей учётки; чужой или неизвестный — 404.
func (h *AuthHandler) RevokeToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	id, ok := common.PathUUID(w, r, common.PathTokenID)
	if !ok {
		return
	}

	found, err := h.sessions.RevokeToken(ctx, p.AccountID, id)
	if err != nil {
		h.log.ErrorContext(ctx, "revoke api token", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if !found {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
