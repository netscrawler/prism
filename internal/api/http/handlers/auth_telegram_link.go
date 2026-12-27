package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/errors"
	"prism/internal/pkg/httplib"
)

var telegramUsername = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{4,31}$`)

// WithTelegramBotUsername задаёт проверку доступности бота и имя из getMe.
func (h *AuthHandler) WithTelegramBotUsername(
	name string,
	current func(context.Context) bool,
) *AuthHandler {
	if !telegramUsername.MatchString(name) {
		name = ""
	}

	h.botUsername = name
	h.botCurrent = current

	return h
}

// IssueTelegramLinkCode возвращает одноразовый код в ответе на запрос из сессии.
func (h *AuthHandler) IssueTelegramLinkCode(
	w http.ResponseWriter,
	r *http.Request,
) {
	ctx := r.Context()
	p, ok := principal(w, r)

	if !ok {
		return
	}

	code, expires, err := h.sessions.IssueTelegramLinkCode(
		ctx,
		p.AccountID,
		p.SessionID,
	)
	if err != nil {
		if herr, ok := httperrors.FromDomain(err); ok {
			herr.WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(
			ctx,
			"issue telegram link code",
			slog.Any("error", err),
		)
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	response := dto.TelegramLinkCode{
		BotAvailable: h.botCurrent != nil && h.botCurrent(ctx),
		Code:         code,
		ExpiresAt:    expires.UTC().Format(dto.TimeLayout),
	}
	if response.BotAvailable {
		response.BotUsername = h.botUsername
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusCreated,
		response,
		"write telegram link code response",
	)
}

// UnlinkTelegram удаляет привязку Telegram и аннулирует код текущей учётки.
func (h *AuthHandler) UnlinkTelegram(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	if err := h.sessions.UnlinkTelegram(
		r.Context(),
		p.AccountID,
		p.SessionID,
	); err != nil {
		writeSvcErr(
			w,
			r,
			h.log,
			"user",
			"unlink telegram",
			p.AccountID.String(),
			err,
		)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UnlinkTelegram удаляет привязку и код целевой учётки по актуальному If-Match.
func (h *UsersHandler) UnlinkTelegram(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	expected, herr := httplib.ParseIfMatch(r, "user", id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if err := h.sessions.AdminUnlinkTelegram(
		r.Context(),
		p,
		id,
		expected,
	); err != nil {
		h.writeAdminErr(w, r, "admin unlink telegram", id.String(), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
