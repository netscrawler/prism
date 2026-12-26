package handlers

import (
	"context"
	"errors"
	"net/http"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/dto"
	"prism/internal/auth"
	"prism/internal/keys"
	"prism/internal/pkg/httplib"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
)

// TopicForum проверяет форум и создаёт тему через Telegram Bot API.
type TopicForum interface {
	CheckForum(context.Context, int64) (string, error)
	CreateTopic(context.Context, int64, string) (int32, error)
}

func (h *SharedEntitiesHandler) topicAccess(
	ctx context.Context,
	chat int64,
	member, edit bool,
) string {
	p, _ := auth.PrincipalFrom(ctx)
	if !edit || !auth.HasPerm(p, auth.PermManageDelivery) {
		return "forbidden"
	}

	if !member {
		return "not_member"
	}

	check, cancel := context.WithTimeout(ctx, 5*time.Second)

	defer cancel()

	reason, err := h.forum.CheckForum(check, chat)
	if err != nil {
		return "unavailable"
	}

	if reason != "" {
		return reason
	}

	return "allowed"
}

// ListTopics возвращает сохранённые темы и при недоступности Telegram.
func (h *SharedEntitiesHandler) ListTopics(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	ctx := r.Context()

	chat, member, edit, err := h.store.TopicChat(ctx, id)
	if err != nil {
		h.writeError(w, r, shareddelivery.Chat, id, err)

		return
	}

	topics, err := h.store.ListTopics(ctx, id)
	if err != nil {
		h.writeError(w, r, shareddelivery.Chat, id, err)

		return
	}

	respondJSON(w, r, h.log, http.StatusOK, dto.TopicList{
		Items:    topics,
		Complete: false,
		Creation: h.topicAccess(ctx, chat, member, edit),
	}, "write telegram topics")
}

// CreateTopic обрабатывает подтверждённое создание и повтор с тем же ключом.
func (h *SharedEntitiesHandler) CreateTopic(
	w http.ResponseWriter,
	r *http.Request,
) {
	id, ok := common.PathUUID(w, r, common.PathID)
	if !ok {
		return
	}

	if err := h.store.CheckWrite(
		r.Context(),
		shareddelivery.Chat,
		id,
		false,
	); err != nil {
		h.writeError(w, r, shareddelivery.Chat, id, err)

		return
	}

	key, ok := runKey(w, r)
	if !ok {
		return
	}

	input, failure := httplib.Decode[dto.CreateTopicRequest](r, h.maxBody)
	if failure != nil {
		failure.WriteCtx(w, r)

		return
	}

	if keys.Validate(input.Name) != nil {
		httplib.ValidationFailed("Invalid topic name", httplib.FieldError{Path: new("/name"), Code: "invalid", Message: "Expected a topic name of 1–128 characters"}).
			WriteCtx(w, r)

		return
	}

	topic, err := h.createTopic(r.Context(), id, key, input.Name)
	if err == nil {
		respondJSON(
			w,
			r,
			h.log,
			http.StatusCreated,
			topic,
			"write telegram topic",
		)

		return
	}

	switch {
	case errors.Is(err, shareddelivery.ErrTopicRejected):
		httplib.NewHTTPError(http.StatusUnprocessableEntity, "topic_rejected", "Telegram rejected topic creation").
			WriteCtx(w, r)

	case errors.Is(err, shareddelivery.ErrKeyConflict):
		httplib.NewHTTPError(http.StatusConflict, "idempotency_conflict", "Key already used for another request").
			WriteCtx(w, r)

	case errors.Is(err, shareddelivery.ErrTopicPending):
		httplib.NewHTTPError(http.StatusConflict, "topic_pending", "Check the topic in Telegram").
			WriteCtx(w, r)

	default:
		if response, ok := errors.AsType[*httplib.HTTPError](err); ok {
			response.WriteCtx(w, r)

			return
		}

		h.writeError(w, r, shareddelivery.Chat, id, err)
	}
}

func (h *SharedEntitiesHandler) createTopic(
	ctx context.Context,
	id uuid.UUID,
	key, name string,
) (*shareddelivery.Topic, error) {
	p, _ := auth.PrincipalFrom(ctx)
	result, err := h.store.LookupTopicOperation(ctx, p.AccountID, id, key, name)

	if result != nil || err != nil {
		return result, err
	}

	chat, member, edit, err := h.store.TopicChat(ctx, id)
	if err != nil {
		return nil, err
	}

	switch reason := h.topicAccess(ctx, chat, member, edit); reason {
	case "allowed":
	case "unavailable":
		return nil, httplib.NewHTTPError(
			http.StatusBadGateway,
			"telegram_unavailable",
			"Cannot check Telegram forum",
		)

	default:
		return nil, httplib.NewHTTPError(
			http.StatusUnprocessableEntity,
			reason,
			"Cannot create a topic in this chat",
		)
	}

	result, err = h.store.ReserveTopic(ctx, p.AccountID, id, key, name)
	if result != nil || err != nil {
		return result, err
	}

	pending := httplib.NewHTTPError(
		http.StatusBadGateway,
		"topic_pending",
		"Check the topic in Telegram",
	)
	send, cancel := context.WithTimeout(ctx, 10*time.Second)

	defer cancel()

	thread, err := h.forum.CreateTopic(send, chat, name)
	// Клиент может отключиться после отправки запроса в Telegram.
	save, done := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer done()

	if errors.Is(err, shareddelivery.ErrTopicRejected) {
		if saveErr := h.store.RejectTopic(
			save,
			p.AccountID,
			key,
		); saveErr != nil {
			h.log.ErrorContext(save, "save rejected telegram topic", "chat", id)
		}

		return nil, err
	}

	if err != nil || thread <= 0 {
		return nil, pending
	}

	topic := shareddelivery.Topic{ThreadID: thread, Name: name}
	if err := h.store.FinishTopic(
		save,
		p.AccountID,
		id,
		key,
		topic,
	); err != nil {
		h.log.ErrorContext(save, "save created telegram topic", "chat", id)

		return nil, pending
	}

	return &topic, nil
}
