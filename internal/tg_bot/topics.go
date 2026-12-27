package tgbot

import (
	"context"
	"errors"
	"math"
	"strings"

	"prism/internal/keys"
	"prism/internal/shareddelivery"

	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	th "github.com/mymmrac/telego/telegohandler"
)

// TopicBot проверяет форум и создаёт темы через настроенного бота Prism.
type TopicBot struct {
	Bot     *telego.Bot
	Current func(context.Context) bool
}

// CheckForum возвращает причину запрета или пустую строку при наличии прав.
func (b TopicBot) CheckForum(
	ctx context.Context,
	chatID int64,
) (string, error) {
	if b.Bot == nil || !b.Current(ctx) {
		return "bot_forbidden", nil
	}

	chat := telego.ChatID{ID: chatID}

	info, err := b.Bot.GetChat(ctx, &telego.GetChatParams{ChatID: chat})
	if err != nil {
		return "", err
	}

	if info == nil || info.ID != chatID {
		return "", errors.New("unexpected telegram chat")
	}

	if info.Type != telego.ChatTypeSupergroup || !info.IsForum {
		return "not_forum", nil
	}

	id := b.Bot.ID()

	member, err := b.Bot.GetChatMember(
		ctx,
		&telego.GetChatMemberParams{ChatID: chat, UserID: id},
	)
	if err != nil {
		return "", err
	}

	if member == nil || id <= 0 || member.MemberUser().ID != id {
		return "", errors.New("unexpected telegram member")
	}

	admin, ok := member.(*telego.ChatMemberAdministrator)
	if !ok || !admin.CanManageTopics {
		return "bot_forbidden", nil
	}

	return "", nil
}

// CreateTopic выполняет один вызов, даже если исход запроса неизвестен.
func (b TopicBot) CreateTopic(
	ctx context.Context,
	chatID int64,
	name string,
) (int32, error) {
	if b.Bot == nil || !b.Current(ctx) {
		return 0, shareddelivery.ErrTopicRejected
	}

	topic, err := b.Bot.CreateForumTopic(
		ctx,
		&telego.CreateForumTopicParams{
			ChatID: telego.ChatID{ID: chatID},
			Name:   name,
		},
	)
	if err != nil {
		if api, ok := errors.AsType[*telegoapi.Error](
			err,
		); ok && api.ErrorCode >= 400 &&
			api.ErrorCode < 500 {
			return 0, shareddelivery.ErrTopicRejected
		}

		return 0, err
	}

	if !b.Current(ctx) || topic == nil || topic.MessageThreadID <= 0 ||
		topic.MessageThreadID > math.MaxInt32 {
		return 0, errors.New("unexpected telegram thread id")
	}

	return int32(topic.MessageThreadID), nil
}

type applyTopic func(context.Context, shareddelivery.TopicEvent) error

func topicEvent(
	msg *telego.Message,
	updateID int,
) (shareddelivery.TopicEvent, bool) {
	if msg == nil || msg.Chat.Type != telego.ChatTypeSupergroup ||
		!msg.Chat.IsForum ||
		msg.Chat.ID == 0 ||
		msg.MessageThreadID <= 0 ||
		msg.MessageThreadID > math.MaxInt32 ||
		msg.Date <= 0 {
		return shareddelivery.TopicEvent{}, false
	}

	return shareddelivery.TopicEvent{
		ChatID:    msg.Chat.ID,
		ThreadID:  int32(msg.MessageThreadID),
		Timestamp: msg.Date,
		UpdateID:  int64(updateID),
	}, true
}

func serviceTopic(update telego.Update) (shareddelivery.TopicEvent, bool) {
	msg := update.Message
	event, ok := topicEvent(msg, update.UpdateID)

	if !ok {
		return event, false
	}

	switch {
	case msg.ForumTopicCreated != nil:
		event.Name = msg.ForumTopicCreated.Name
		event.Closed = new(false)

	case msg.ForumTopicEdited != nil:
		event.Name = msg.ForumTopicEdited.Name
	case msg.ForumTopicClosed != nil:
		event.Closed = new(true)
	case msg.ForumTopicReopened != nil:
		event.Closed = new(false)
	}

	return event, event.Name != "" || event.Closed != nil
}

func (save applyTopic) register(ctx *th.Context, msg telego.Message) error {
	event, ok := topicEvent(&msg, ctx.UpdateID())
	if !ok || !msg.IsTopicMessage || msg.SenderChat != nil {
		return nil
	}

	parts := th.CommandRegexp.FindStringSubmatch(msg.Text)
	if target := parts[th.CommandMatchBotUsernameGroup]; target != "" &&
		!strings.EqualFold(target, ctx.Bot().Username()) {
		return nil
	}

	event.Name = strings.TrimSpace(parts[th.CommandMatchArgsGroup])

	text := "Укажите название темы после /topic (от 1 до 128 символов)."

	if keys.Validate(event.Name) == nil {
		text = "Тема зарегистрирована. Обновите список в Prism."
		if err := save(ctx, event); err != nil {
			text = "Не удалось зарегистрировать тему в Prism."
		}
	}

	_, err := ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID:          msg.Chat.ChatID(),
		MessageThreadID: msg.MessageThreadID,
		Text:            text,
	})

	return err
}
