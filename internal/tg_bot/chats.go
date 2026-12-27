package tgbot

import (
	"context"
	"errors"
	"time"

	"prism/internal/models"
	"prism/internal/shareddelivery"

	"github.com/mymmrac/telego"
)

// Updates подтверждает события участия и тем только после записи, остальные передаёт маршрутизатору.
type Updates struct {
	Bot        *telego.Bot
	BotPoll    time.Duration
	Commands   chan<- telego.Update
	ApplyTopic applyTopic
	Check      func(context.Context) error
	offset     int
	expected   int
}

// Poll получает очередную порцию обновлений Telegram.
func (u *Updates) Poll(
	ctx context.Context,
	save func(shareddelivery.ChatEvent) error,
) error {
	req, cancel := context.WithTimeout(
		ctx,
		max(30*time.Second, u.BotPoll+10*time.Second),
	)
	defer cancel()

	updates, err := u.Bot.GetUpdates(req, &telego.GetUpdatesParams{
		Offset:  u.offset,
		Timeout: int(u.BotPoll / time.Second),
		AllowedUpdates: []string{
			telego.MessageUpdates,
			telego.CallbackQueryUpdates,
			telego.MyChatMemberUpdates,
		},
	})
	if err != nil {
		return err
	}

	// После подтверждения очереди Telegram может начать новую нумерацию с меньшего ID.
	if len(updates) == 0 {
		u.offset = 0
	}

	for _, update := range updates {
		if update.UpdateID < u.offset {
			continue
		}

		if u.expected != 0 && update.UpdateID > u.expected {
			// Повторно запросим эту же порцию после приостановки доставки.
			u.offset, u.expected = update.UpdateID, update.UpdateID

			return errors.New("gap in telegram updates")
		}

		if u.Check != nil {
			if err := u.Check(ctx); err != nil {
				return err
			}
		}

		topic, isTopic := serviceTopic(update)
		switch {
		case update.MyChatMember != nil:
			if event, ok := chatEvent(u.Bot.ID(), update); ok {
				if err := save(event); err != nil {
					return err
				}
			}

		case isTopic:
			topicErr := u.ApplyTopic(ctx, topic)
			if topicErr != nil &&
				!errors.Is(topicErr, shareddelivery.ErrNotFound) {
				return topicErr
			}

		default:
			select {
			case <-ctx.Done():
				return ctx.Err()
			case u.Commands <- update.WithContext(ctx):
			}
		}

		u.offset = update.UpdateID + 1
		u.expected = u.offset
	}

	return nil
}

func chatEvent(
	botID int64,
	update telego.Update,
) (shareddelivery.ChatEvent, bool) {
	change := update.MyChatMember
	if change == nil || change.NewChatMember == nil ||
		change.NewChatMember.MemberUser().ID != botID ||
		change.Chat.ID == 0 ||
		change.Date <= 0 {
		return shareddelivery.ChatEvent{}, false
	}

	switch change.Chat.Type {
	case telego.ChatTypeGroup,
		telego.ChatTypeSupergroup,
		telego.ChatTypeChannel:
	default:
		return shareddelivery.ChatEvent{}, false
	}

	return shareddelivery.ChatEvent{
		Channel: models.ChatTypeTg, ChatID: change.Chat.ID,
		Title: change.Chat.Title, Type: change.Chat.Type,
		Timestamp: change.Date * 1000, UpdateID: int64(update.UpdateID),
		Membership: membership(change.NewChatMember),
	}, true
}

func membership(member telego.ChatMember) string {
	if member.MemberIsMember() {
		return "member"
	}

	return "left"
}

// Lookup проверяет участие именно своего бота в известном чате.
func (u *Updates) Lookup(
	ctx context.Context,
	id int64,
) (shareddelivery.ChatEvent, error) {
	chat := telego.ChatID{ID: id}

	member, err := u.Bot.GetChatMember(
		ctx,
		&telego.GetChatMemberParams{ChatID: chat, UserID: u.Bot.ID()},
	)
	if err != nil {
		return shareddelivery.ChatEvent{}, err
	}

	if member == nil || member.MemberUser().ID != u.Bot.ID() {
		return shareddelivery.ChatEvent{}, errors.New(
			"unexpected telegram member",
		)
	}

	current := shareddelivery.ChatEvent{Membership: membership(member)}
	if member.MemberIsMember() {
		info, err := u.Bot.GetChat(ctx, &telego.GetChatParams{ChatID: chat})
		if err != nil {
			return shareddelivery.ChatEvent{}, err
		}

		if info == nil || info.ID != id {
			return shareddelivery.ChatEvent{}, errors.New(
				"unexpected telegram chat",
			)
		}

		current.Title, current.Type = info.Title, info.Type
	}

	return current, nil
}
