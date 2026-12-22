package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/errors"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
)

// UsersHandler — админские операции над учётками (API-USR-01..04): список,
// создание, чтение, полная замена, удаление, разблокировка, завершение
// сессий и управление API-токенами. Все маршруты — под правом users.manage.
type UsersHandler struct {
	// admin сервис администрирования учётных записей.
	admin *auth.Admin
	// sessions сервис серверных сессий.
	sessions *auth.Sessions
	// maxBody максимальный размер тела запроса в байтах.
	maxBody int64
	// log журнал событий обработчика.
	log *slog.Logger
}

// NewUsersHandler создаёт UsersHandler.
func NewUsersHandler(
	admin *auth.Admin,
	sessions *auth.Sessions,
	maxBody int64,
	log *slog.Logger,
) *UsersHandler {
	return &UsersHandler{
		admin:    admin,
		sessions: sessions,
		maxBody:  maxBody,
		log:      log,
	}
}

// writeSvcErr маппит общий хвост ошибок сервисов ЛК: конфликт ревизии —
// 409 с актуальным ETag (resource в теге), *httplib.HTTPError — как есть,
// остальное — 500 и лог.
func writeSvcErr(
	w http.ResponseWriter,
	r *http.Request,
	log *slog.Logger,
	resource, op, id string,
	err error,
) {
	var vc *models.VersionConflictError

	if errors.As(err, &vc) && id != "" {
		httplib.VersionConflict(resource, id, vc.Current).WriteCtx(w, r)

		return
	}

	if he, ok := httperrors.FromDomain(err); ok {
		he.WriteCtx(w, r)

		return
	}

	if he, ok := errors.AsType[*httplib.HTTPError](err); ok {
		he.WriteCtx(w, r)

		return
	}

	log.ErrorContext(r.Context(), op, slog.Any("error", err))
	httplib.ErrInternal.WriteCtx(w, r)
}

// writeAdminErr маппит ошибки сервиса учёток в HTTP-ответы: сентинелы —
// в свои статусы и kind'ы, общий хвост — writeSvcErr.
func (h *UsersHandler) writeAdminErr(
	w http.ResponseWriter,
	r *http.Request,
	op, id string,
	err error,
) {
	writeSvcErr(w, r, h.log, "user", op, id, err)
}

// List возвращает страницу учёток с фильтрами q/source/role/disabled.
func (h *UsersHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	page, herr := httplib.ParsePage(r, "source", "role", "disabled")
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	f := auth.AdminListFilter{
		//nolint:gosec // ParsePage ограничивает limit 1..200 и offset >= 0
		Limit: int32(page.Limit), Offset: int32(page.Offset),
	}

	if page.Q != "" {
		f.Q = &page.Q
	}

	if err := applyUserFilters(r, &f); err != nil {
		err.WriteCtx(w, r)

		return
	}

	items, total, err := h.admin.List(ctx, f)
	if err != nil {
		h.writeAdminErr(w, r, "list users", "", err)

		return
	}

	users := make([]dto.User, 0, len(items))
	for _, acc := range items {
		users = append(users, dto.UserFrom(acc))
	}

	if err := httplib.RespondJSON(
		w, http.StatusOK, httplib.NewList(users, int(total)),
	); err != nil {
		h.log.WarnContext(ctx, "write users response", slog.Any("error", err))
	}
}

// applyUserFilters читает значения фильтров списка учёток; неизвестное
// значение — 400 invalid_query.
func applyUserFilters(
	r *http.Request,
	f *auth.AdminListFilter,
) *httplib.HTTPError {
	q := r.URL.Query()

	invalidQuery := func(msg string) *httplib.HTTPError {
		return httplib.NewHTTPError(
			http.StatusBadRequest, "invalid_query", msg,
		)
	}

	if v := q.Get("source"); v != "" {
		if v != "local" && v != "ldap" {
			return invalidQuery("source must be local or ldap")
		}

		f.Source = &v
	}

	if v := q.Get("role"); v != "" {
		if v != auth.RoleAdmin && v != auth.RoleEditor && v != auth.RoleViewer {
			return invalidQuery("role must be admin, editor or viewer")
		}

		f.Role = &v
	}

	if v := q.Get("disabled"); v != "" {
		if v != "true" && v != "false" {
			return invalidQuery("disabled must be true or false")
		}

		b := v == "true"

		f.Disabled = &b
	}

	return nil
}

// Create создаёт local-учётку с начальным паролем; группы назначаются сразу.
func (h *UsersHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	req, herr := httplib.Decode[dto.UserCreateRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	groups, herr := parseGroupIDs(req.Groups)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	acc, err := h.admin.Create(ctx, auth.AdminCreate{
		Login:       req.Login,
		DisplayName: req.DisplayName,
		Email:       req.Email,
		Role:        req.Role,
		Permissions: req.Permissions,
		GroupIDs:    groups,
		Password:    req.Password,
	})
	if err != nil {
		h.writeAdminErr(w, r, "create user", "", err)

		return
	}

	if err := httplib.RespondJSON(
		w, http.StatusCreated, dto.UserFrom(acc),
	); err != nil {
		h.log.WarnContext(ctx, "write user response", slog.Any("error", err))
	}
}

// parseGroupIDs разбирает ID групп из запроса; не-uuid — 422 по полю groups.
func parseGroupIDs(ids []string) ([]uuid.UUID, *httplib.HTTPError) {
	out := make([]uuid.UUID, 0, len(ids))

	for _, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, httplib.ValidationFailed(
				"request validation failed",
				httplib.FieldError{
					Field: "groups", Code: "format",
					Message: "groups must be an array of UUIDs",
				},
			)
		}

		out = append(out, id)
	}

	return out, nil
}

// Get возвращает учётку с ETag её ревизии.
func (h *UsersHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	acc, err := h.admin.Get(ctx, id)
	if err != nil {
		h.writeAdminErr(w, r, "get user", id.String(), err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag("user", id.String(), acc.Revision))

	if err := httplib.RespondJSON(
		w, http.StatusOK, dto.UserFrom(acc),
	); err != nil {
		h.log.WarnContext(ctx, "write user response", slog.Any("error", err))
	}
}

// Update меняет учётку или статус LDAP под If-Match.
func (h *UsersHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	expected, herr := httplib.ParseIfMatch(r, "user", id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	req, herr := httplib.Decode[dto.UserUpdateRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	if req.Disabled == nil {
		httplib.ValidationFailed("disabled must be a boolean", httplib.FieldError{
			Field:   "disabled",
			Code:    "required",
			Message: "disabled is required",
		}).
			WriteCtx(w, r)

		return
	}

	update := auth.AdminUpdate{
		ExpectedRevision: expected, Disabled: *req.Disabled,
		LDAPStatusOnly: req.UserUpdateFields == nil,
	}
	if !update.LDAPStatusOnly {
		if req.DisplayName == nil || req.Email == nil || req.Role == nil ||
			req.Permissions == nil || req.Groups == nil {
			httplib.ValidationFailed("all user fields are required for replacement").
				WriteCtx(w, r)

			return
		}

		update.DisplayName, update.Email, update.Role = *req.DisplayName, *req.Email, *req.Role
		update.Permissions = req.Permissions

		update.GroupIDs, herr = parseGroupIDs(req.Groups)
		if herr != nil {
			herr.WriteCtx(w, r)

			return
		}
	}

	acc, err := h.admin.Update(ctx, actorID(ctx), id, update)
	if err != nil {
		h.writeAdminErr(w, r, "update user", id.String(), err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag("user", id.String(), acc.Revision))

	if err := httplib.RespondJSON(
		w, http.StatusOK, dto.UserFrom(acc),
	); err != nil {
		h.log.WarnContext(ctx, "write user response", slog.Any("error", err))
	}
}

// Delete удаляет учётку.
func (h *UsersHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	if err := h.admin.Delete(ctx, actorID(ctx), id); err != nil {
		h.writeAdminErr(w, r, "delete user", id.String(), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Unlock снимает временную блокировку входа учётки.
func (h *UsersHandler) Unlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	if err := h.admin.Unlock(ctx, id); err != nil {
		h.writeAdminErr(w, r, "unlock user", id.String(), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// EvictSessions завершает все сессии учётки (только сессии, не токены).
func (h *UsersHandler) EvictSessions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	if err := h.admin.EvictAccountSessions(ctx, id); err != nil {
		h.writeAdminErr(w, r, "evict user sessions", id.String(), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ListUserTokens возвращает действующие API-токены учётки без значений.
func (h *UsersHandler) ListUserTokens(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	if _, err := h.admin.Get(ctx, id); err != nil {
		h.writeAdminErr(w, r, "list user tokens", id.String(), err)

		return
	}

	rows, err := h.sessions.ListTokens(ctx, id)
	if err != nil {
		h.log.ErrorContext(ctx, "list user tokens", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	tokens := make([]dto.Token, 0, len(rows))
	for _, row := range rows {
		tokens = append(tokens, dto.TokenFrom(row))
	}

	if err := httplib.RespondJSON(
		w, http.StatusOK, httplib.NewList(tokens, len(tokens)),
	); err != nil {
		h.log.WarnContext(ctx, "write tokens response", slog.Any("error", err))
	}
}

// RevokeUserToken отзывает API-токен учётки; неизвестный — 404.
func (h *UsersHandler) RevokeUserToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathUserID)
	if !ok {
		return
	}

	tokID, ok := common.PathUUID(w, r, common.PathTokenID)
	if !ok {
		return
	}

	found, err := h.sessions.RevokeToken(ctx, id, tokID)
	if err != nil {
		h.log.ErrorContext(ctx, "revoke user token", slog.Any("error", err))
		httplib.ErrInternal.WriteCtx(w, r)

		return
	}

	if !found {
		httplib.ErrNotFound.WriteCtx(w, r)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// actorID — учётка актора из контекста аутентификации; маршируется в
// uuid.Nil, если Principal нет (свойственный только тестам случай: маршруты
// стоят за Authenticate).
func actorID(ctx context.Context) uuid.UUID {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return uuid.Nil
	}

	return p.AccountID
}
