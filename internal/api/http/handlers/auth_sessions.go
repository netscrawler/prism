package handlers

import (
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// Logout удаляет текущую сессию. Без действующей сессии только очищает cookie.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	c, err := r.Cookie(auth.CookieName)
	if err != nil || c.Value == "" {
		h.noContent(w)

		return
	}

	p, ok, err := h.sessions.Lookup(ctx, c.Value)
	if err != nil {
		if herr, mapped := httperrors.FromDomain(err); mapped {
			herr.WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(ctx, "lookup session", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if !ok {
		h.noContent(w)

		return
	}

	if !common.CheckCSRF(r, p, h.origin) {
		common.ErrCSRF.WriteCtx(w, r)

		return
	}

	if _, err := h.sessions.Delete(
		common.WithSession(
			r,
			p,
			h.trusted,
		),
		p.AccountID,
		p.SessionID,
		"auth.logout",
	); err != nil {
		h.log.ErrorContext(ctx, "delete session", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	h.noContent(w)
}

// noContent записывает успешный ответ без тела.
func (h *AuthHandler) noContent(w http.ResponseWriter) {
	http.SetCookie(w, common.ClearSessionCookie(h.cookieSecure))
	w.WriteHeader(http.StatusNoContent)
}

// Me возвращает профиль текущей учётки.
func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	p, ok := principal(w, r)
	if !ok {
		return
	}

	groups, ok := h.accountGroups(w, r, p.AccountID)
	if !ok {
		return
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		dto.Me(p, groups, h.reportTimezone),
		"write me response",
	)
}

// accountGroups пишет ошибку HTTP при сбое чтения групп для профиля.
func (h *AuthHandler) accountGroups(
	w http.ResponseWriter,
	r *http.Request,
	accountID uuid.UUID,
) ([]sqlcgen.ListSessionGroupsRow, bool) {
	ctx := r.Context()

	groups, err := h.sessions.AccountGroups(ctx, accountID)
	if err != nil {
		h.log.ErrorContext(ctx, "list account groups", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return nil, false
	}

	return groups, true
}

// ListSessions возвращает сессии текущей учётки.
func (h *AuthHandler) ListSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	rows, err := h.sessions.List(ctx, p.AccountID)
	if err != nil {
		h.log.ErrorContext(ctx, "list sessions", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	items := make([]dto.Session, 0, len(rows))

	for _, row := range rows {
		items = append(items, dto.SessionFrom(row, p.SessionID))
	}

	respondJSON(
		w,
		r,
		h.log,
		http.StatusOK,
		httplib.NewList(items, len(items)),
		"write sessions response",
	)
}

// DeleteSession завершает сессию текущей учётки; чужая или неизвестная — 404.
func (h *AuthHandler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	id, ok := common.PathUUID(w, r, common.PathSessionID)
	if !ok {
		return
	}

	deleted, err := h.sessions.Delete(ctx, p.AccountID, id, "session.delete")
	if err != nil {
		h.log.ErrorContext(ctx, "delete session", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if !deleted {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	if id == p.SessionID {
		http.SetCookie(w, common.ClearSessionCookie(h.cookieSecure))
	}

	w.WriteHeader(http.StatusNoContent)
}
