package handlers

import (
	"log/slog"
	"net/http"

	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// principal получает авторизованного пользователя из запроса.
func principal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		httplib.ErrUnauthorized.WriteCtx(w, r)

		return auth.Principal{}, false
	}

	return p, true
}

// respondJSON записывает JSON-ответ и регистрирует ошибку записи.
func respondJSON(
	w http.ResponseWriter,
	r *http.Request,
	log *slog.Logger,
	status int,
	v any,
	message string,
) {
	if err := httplib.RespondJSON(w, status, v); err != nil {
		log.WarnContext(r.Context(), message, slog.Any("error", err))
	}
}
