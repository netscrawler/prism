package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/errors"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// ChangePassword меняет пароль текущей учётки. Только по сессии: текущая
// сессия заменяется новой (новая cookie и CSRF), остальные завершаются.
func (h *AuthHandler) ChangePassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	if p.Method != audit.MethodSession {
		common.ErrSessionRequired.WriteCtx(w, r)

		return
	}

	req, herr := httplib.Decode[dto.ChangePasswordRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	groups, ok := h.accountGroups(w, r, p.AccountID)
	if !ok {
		return
	}

	acc, token, csrf, err := h.sessions.ChangePassword(
		ctx,
		p.AccountID,
		req.CurrentPassword,
		req.NewPassword,
		httplib.ClientIP(r, h.trusted),
		r.UserAgent(),
	)
	switch {
	case errors.Is(err, auth.ErrInvalidCredentials):
		httperrors.InvalidCredentials("invalid current password").WriteCtx(w, r)

		return

	case err != nil:
		if herr, ok := httperrors.FromDomain(err); ok {
			herr.WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(ctx, "change password", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	http.SetCookie(w, common.SessionCookie(token, h.cookieSecure))

	if err := httplib.RespondJSON(
		w,
		http.StatusOK,
		dto.Me(auth.Principal{
			Method:      audit.MethodSession,
			AccountID:   acc.ID,
			Login:       acc.Login,
			DisplayName: acc.DisplayName,
			Email:       acc.Email,
			Source:      acc.Source,
			Role:        acc.Role,
			Permissions: auth.EffectivePermissions(
				acc.Role,
				acc.Permissions,
			),
			TelegramLinked: acc.TelegramLinked,
			CSRFToken:      csrf,
		}, groups, h.reportTimezone),
	); err != nil {
		h.log.WarnContext(
			ctx,
			"write password response",
			slog.Any("error", err),
		)
	}
}

// ResetPassword задаёт local-учётке новый пароль от имени админа; себе — 409:
// для своей учётки используется смена с текущим паролем.
func (h *AuthHandler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	p, ok := principal(w, r)
	if !ok {
		return
	}

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	if id == p.AccountID {
		httperrors.SelfModification("use password change with the current password instead").
			WriteCtx(w, r)

		return
	}

	req, herr := httplib.Decode[dto.ResetPasswordRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if err := h.sessions.ResetPassword(ctx, id, req.NewPassword); err != nil {
		if herr, ok := httperrors.FromDomain(err); ok {
			herr.WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(ctx, "reset password", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
