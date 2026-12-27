// Package handlers обрабатывает HTTP-запросы личного кабинета.
package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// AuthHandler обслуживает маршруты /api/v1/auth.
type AuthHandler struct {
	// login хранит значение login.
	login *auth.Login
	// sessions сервис серверных сессий.
	sessions *auth.Sessions
	// trusted хранит значение trusted.
	trusted []netip.Prefix
	// origin разрешённый источник запросов.
	origin string
	// reportTimezone содержит настроенную IANA-зону отчётов.
	reportTimezone string
	// botUsername — публичное имя для личного чата с ботом.
	botUsername string
	botCurrent  func(context.Context) bool
	// cookieSecure хранит значение cookie secure.
	cookieSecure bool
	// maxBody максимальный размер тела запроса в байтах.
	maxBody int64
	// log журнал событий обработчика.
	log *slog.Logger
}

// NewAuthHandler создаёт обработчик авторизации с зависимостями.
func NewAuthHandler(
	login *auth.Login,
	sessions *auth.Sessions,
	trusted []netip.Prefix,
	publicOrigin, reportTimezone string,
	cookieSecure bool,
	maxBody int64,
	log *slog.Logger,
) *AuthHandler {
	return &AuthHandler{
		login:          login,
		sessions:       sessions,
		trusted:        trusted,
		origin:         publicOrigin,
		reportTimezone: reportTimezone,
		cookieSecure:   cookieSecure,
		maxBody:        maxBody,
		log:            log,
	}
}

// Login проверяет учётные данные и открывает сессию (cookie + CSRF-токен в теле).
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(httplib.Authorization) != "" {
		httplib.NewHTTPError(
			http.StatusBadRequest, "unsupported_auth_method",
			"login does not accept Authorization header",
		).WriteCtx(w, r)

		return
	}

	req, herr := httplib.Decode[dto.LoginRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	ctx := r.Context()
	ip := httplib.ClientIP(r, h.trusted)

	acc, err := h.login.Check(ctx, req.Login, req.Password, ip)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		httperrors.InvalidCredentials("invalid login or password").
			WriteCtx(w, r)

		return
	}

	// LDAP-ошибки сохраняют отдельные коды для клиента без создания сессии.
	if errors.Is(err, auth.ErrNoRole) {
		httplib.NewHTTPError(http.StatusUnauthorized, "no_role", "no LDAP role mapped").
			WriteCtx(w, r)

		return
	}

	if errors.Is(err, auth.ErrLDAPUnavailable) {
		httplib.NewHTTPError(http.StatusServiceUnavailable, "ldap_unavailable", "LDAP unavailable").
			WriteCtx(w, r)

		return
	}

	if err != nil {
		h.log.ErrorContext(ctx, "check credentials", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	groups, ok := h.accountGroups(w, r, acc.ID)
	if !ok {
		return
	}

	var presented string

	if c, cerr := r.Cookie(auth.CookieName); cerr == nil {
		presented = c.Value
	}

	token, csrf, err := h.sessions.Create(
		ctx,
		acc,
		presented,
		ip,
		r.UserAgent(),
	)
	if err != nil {
		if herr, ok := httperrors.FromDomain(err); ok {
			herr.WriteCtx(w, r)

			return
		}

		h.log.ErrorContext(ctx, "create session", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	http.SetCookie(w, common.SessionCookie(token, h.cookieSecure))

	if err := httplib.RespondJSON(
		w,
		http.StatusOK,
		dto.Me(auth.Principal{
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
			MustChangePassword: acc.MustChangePassword,
			TelegramLinked:     acc.TelegramLinked,
			CSRFToken:          csrf,
		}, groups, h.reportTimezone),
	); err != nil {
		h.log.WarnContext(ctx, "write login response", slog.Any("error", err))
	}
}
