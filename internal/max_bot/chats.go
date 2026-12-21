package maxbot

import (
	"context"
	"errors"
	"time"

	"prism/internal/models"
	"prism/internal/shareddelivery"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	"github.com/max-messenger/max-bot-api-client-go/v2/model"
)

// Updates хранит позицию подтверждённых обновлений MAX.
type Updates struct {
	Bot    *maxcli.Api
	marker int64
}

// Poll сохраняет только события участия самого бота.
func (u *Updates) Poll(
	ctx context.Context,
	save func(shareddelivery.ChatEvent) error,
) error {
	updates, next, err := u.Bot.Subscriptions.GetUpdates(ctx, u.marker)
	if err != nil {
		return err
	}

	for _, update := range updates {
		if update.ChatID == 0 || update.Timestamp <= 0 ||
			(update.UpdateType != model.UpdateBotAdded && update.UpdateType != model.UpdateBotRemoved) {
			continue
		}

		event := shareddelivery.ChatEvent{
			Channel:    models.ChatTypeMax,
			ChatID:     update.ChatID,
			Timestamp:  update.Timestamp,
			Type:       string(model.ChatTypeChat),
			Membership: "left",
		}
		if update.IsChannel {
			event.Type = string(model.ChatTypeChannel)
		}

		if update.UpdateType == model.UpdateBotAdded {
			event.Added = true

			req, cancel := context.WithTimeout(ctx, 10*time.Second)
			current, err := u.Lookup(req, update.ChatID)

			cancel()

			if err != nil {
				event.Membership = "unknown"
			} else {
				event.Membership, event.Type, event.Title = current.Membership, current.Type, current.Title
			}
		}

		if err := save(event); err != nil {
			return err
		}
	}

	u.marker = next

	return nil
}

// Lookup сверяет статус и название чата MAX по его исходному ID.
func (u *Updates) Lookup(
	ctx context.Context,
	id int64,
) (shareddelivery.ChatEvent, error) {
	chat, err := u.Bot.Chats.GetChat(ctx, id)
	if err != nil {
		return shareddelivery.ChatEvent{}, err
	}

	if chat.ChatID != id || chat.Type == "" {
		return shareddelivery.ChatEvent{}, errors.New("unexpected max chat")
	}

	current := shareddelivery.ChatEvent{
		Title: chat.Title,
		Type:  string(chat.Type),
	}
	switch chat.Status {
	case model.ChatStatusActive:
		current.Membership = "member"
	case model.ChatStatusRemoved, model.ChatStatusLeft, model.ChatStatusClosed:
		current.Membership = "left"
	default:
		current.Membership = "unknown"
	}

	return current, nil
}
