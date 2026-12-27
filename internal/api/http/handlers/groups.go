package handlers

import (
	"errors"
	"log/slog"
	"net/http"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

// GroupsHandler — ведение групп доступа (access groups): список,
// создание, чтение, изменение и удаление. Чтение списка — право
// groups.read, остальное — users.manage; права назначаются при регистрации
// маршрутов, не здесь.
type GroupsHandler struct {
	// groups сервис групп доступа.
	groups *auth.Groups
	// maxBody максимальный размер тела запроса в байтах.
	maxBody int64
	// log журнал событий обработчика.
	log *slog.Logger
}

// NewGroupsHandler создаёт GroupsHandler.
func NewGroupsHandler(
	groups *auth.Groups,
	maxBody int64,
	log *slog.Logger,
) *GroupsHandler {
	return &GroupsHandler{
		groups:  groups,
		maxBody: maxBody,
		log:     log,
	}
}

// writeGroupErr маппит ошибки сервиса групп в HTTP-ответы: сентинелы —
// в свои статусы и kind'ы, общий хвост — writeSvcErr.
func (h *GroupsHandler) writeGroupErr(
	w http.ResponseWriter,
	r *http.Request,
	op, id string,
	err error,
) {
	if errors.Is(err, auth.ErrGroupMemberConflict) {
		httplib.NewHTTPError(http.StatusConflict, "version_conflict", "group member changed or was deleted").
			WriteCtx(w, r)

		return
	}

	writeSvcErr(w, r, h.log, "group", op, id, err)
}

// List возвращает все группы без пагинации: admin — полные объекты,
// editor — только ID и имена (API-ROLE-05). Право groups.read выдано обеим
// ролям, проекция выбирается по роли из Principal.
func (h *GroupsHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	list := h.groups.List
	if r.URL.Query().Get("purpose") == "alert" {
		list = h.groups.AlertGroups
	}

	items, err := list(ctx)
	if err != nil {
		h.writeGroupErr(w, r, "list groups", "", err)

		return
	}

	// Editor'у — только ID и имя (API-ROLE-05), полные объекты — admin.
	if p, ok := auth.PrincipalFrom(ctx); !ok || p.Role != auth.RoleAdmin {
		list := make([]dto.GroupRef, 0, len(items))
		for _, g := range items {
			list = append(list, dto.GroupRefFrom(g))
		}

		if err := httplib.RespondJSON(
			w, http.StatusOK, httplib.NewList(list, len(list)),
		); err != nil {
			h.log.WarnContext(
				ctx,
				"write groups response",
				slog.Any("error", err),
			)
		}

		return
	}

	groups := make([]dto.Group, 0, len(items))
	for _, g := range items {
		groups = append(groups, dto.GroupFrom(g))
	}

	if err := httplib.RespondJSON(
		w, http.StatusOK, httplib.NewList(groups, len(groups)),
	); err != nil {
		h.log.WarnContext(ctx, "write groups response", slog.Any("error", err))
	}
}

// Create создаёт группу доступа.
func (h *GroupsHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	req, herr := httplib.Decode[dto.GroupRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	var description string

	if req.Description.Value != nil {
		description = *req.Description.Value
	}

	g, err := h.groups.Create(ctx, req.Name, description, req.MemberChanges...)
	if err != nil {
		h.writeGroupErr(w, r, "create group", "", err)

		return
	}

	if err := httplib.RespondJSON(
		w, http.StatusCreated, dto.GroupFrom(g),
	); err != nil {
		h.log.WarnContext(ctx, "write group response", slog.Any("error", err))
	}
}

// Get возвращает группу с ETag её ревизии.
func (h *GroupsHandler) Get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathGroupID)
	if !ok {
		return
	}

	g, err := h.groups.Get(ctx, id)
	if err != nil {
		h.writeGroupErr(w, r, "get group", id.String(), err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag("group", id.String(), g.Revision))

	if err := httplib.RespondJSON(
		w, http.StatusOK, dto.GroupFrom(g),
	); err != nil {
		h.log.WarnContext(ctx, "write group response", slog.Any("error", err))
	}
}

// Update меняет имя, описание и локальный состав группы под If-Match.
func (h *GroupsHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathGroupID)
	if !ok {
		return
	}

	expected, herr := httplib.ParseIfMatch(r, "group", id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	req, herr := httplib.Decode[dto.GroupRequest](r, h.maxBody)
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	g, err := h.groups.Update(
		ctx,
		id,
		expected,
		req.Name,
		req.Description.Value,
		req.MemberChanges...,
	)
	if err != nil {
		h.writeGroupErr(w, r, "update group", id.String(), err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag("group", id.String(), g.Revision))

	if err := httplib.RespondJSON(
		w, http.StatusOK, dto.GroupFrom(g),
	); err != nil {
		h.log.WarnContext(ctx, "write group response", slog.Any("error", err))
	}
}

const (
	groupImpactTag = "group-removal"
)

// RemovalImpact возвращает сохранённые назначения и отдельную версию для удаления.
func (h *GroupsHandler) RemovalImpact(w http.ResponseWriter, r *http.Request) {
	id, ok := common.PathUUID(w, r, common.PathGroupID)
	if !ok {
		return
	}

	impact, err := h.groups.RemovalImpact(r.Context(), id)
	if err != nil {
		h.writeGroupErr(w, r, "read group removal impact", id.String(), err)

		return
	}

	w.Header().
		Set(httplib.HeaderETag, httplib.ETag(groupImpactTag, id.String(), impact.Revision))

	if err := httplib.RespondJSON(w, http.StatusOK, impact); err != nil {
		h.log.WarnContext(
			r.Context(),
			"write group removal impact",
			slog.Any("error", err),
		)
	}
}

// Delete удаляет группу после подтверждения просмотренного снимка.
func (h *GroupsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, ok := common.PathUUID(w, r, common.PathGroupID)
	if !ok {
		return
	}

	expected, herr := httplib.ParseIfMatch(r, groupImpactTag, id.String())
	if herr != nil {
		herr.WriteCtx(w, r)

		return
	}

	err := h.groups.Delete(ctx, id, expected)
	switch {
	case errors.Is(err, auth.ErrGroupImpactChanged):
		httplib.NewHTTPError(http.StatusConflict, "version_conflict", "group removal impact changed").
			WriteCtx(w, r)

		return

	case errors.Is(err, auth.ErrGroupInUse):
		httplib.NewHTTPError(http.StatusConflict, "resource_in_use", "group is in alert rule scope").
			WriteCtx(w, r)

		return

	case err != nil:
		h.writeGroupErr(w, r, "delete group", id.String(), err)

		return
	}

	w.WriteHeader(http.StatusNoContent)
}
