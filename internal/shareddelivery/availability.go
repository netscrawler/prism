package shareddelivery

import (
	"context"
	"errors"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
)

// DeliveryIssue описывает препятствие отправке в пределах видимости пользователя.
type DeliveryIssue struct {
	Reason      string    `json:"reason"`
	ChatID      uuid.UUID `json:"chat_id,omitzero"`
	RecipientID uuid.UUID `json:"recipient_id,omitzero"`
}

func deliveryReason(
	channels sqlcgen.ActiveDeliveryBotsRow,
	channel string,
	active bool,
	membership string,
	closed bool,
) string {
	var ready bool

	switch channel {
	case models.TelegramRecipient:
		ready = channels.Telegram != ""
	case models.MaxRecipient:
		ready = channels.MaxID != ""
	case models.EmailRecipient:
		ready = channels.Smtp
	case models.SambaRecipient:
		ready = channels.Smb
	}

	switch {
	case !ready:
		return "channel_disabled"
	case channel == models.EmailRecipient || channel == models.SambaRecipient:
		return ""
	case !active:
		return "chat_disabled"
	case membership == "left":
		return "bot_left"
	case membership != membershipMember:
		return "membership_unknown"
	case closed:
		return "topic_closed"
	default:
		return ""
	}
}

func visibleIssue(
	reason string,
	visible bool,
	chat, recipient uuid.UUID,
) *DeliveryIssue {
	if reason == "" {
		return nil
	}

	if !visible {
		return &DeliveryIssue{Reason: "unavailable"}
	}

	return &DeliveryIssue{Reason: reason, ChatID: chat, RecipientID: recipient}
}

func chatIssue(
	channels sqlcgen.ActiveDeliveryBotsRow,
	chat sqlcgen.Chat,
	visible bool,
) *DeliveryIssue {
	reason := deliveryReason(
		channels,
		chat.ChType,
		chat.IsActive,
		chat.Membership,
		false,
	)

	return visibleIssue(reason, visible, chat.PublicID.Bytes, uuid.Nil)
}

// RecipientIssues проверяет все назначения страницы с учётом прав на обе связи.
func RecipientIssues(
	ctx context.Context,
	q *sqlcgen.Queries,
	ids []int32,
) (map[int32]*DeliveryIssue, error) {
	if len(ids) == 0 {
		return map[int32]*DeliveryIssue{}, nil
	}

	channels, err := q.ActiveDeliveryBots(ctx)
	if err != nil {
		return nil, err
	}

	return RecipientIssuesForChannels(ctx, q, ids, channels)
}

// RecipientIssuesForChannels использует те же активные каналы, что и версия подтверждения.
func RecipientIssuesForChannels(
	ctx context.Context,
	q *sqlcgen.Queries,
	ids []int32,
	channels sqlcgen.ActiveDeliveryBotsRow,
) (map[int32]*DeliveryIssue, error) {
	issues := make(map[int32]*DeliveryIssue, len(ids))

	rows, err := q.RecipientDeliveryFacts(
		ctx,
		sqlcgen.RecipientDeliveryFactsParams{Actor: actorID(ctx), Ids: ids},
	)
	if err != nil {
		return nil, err
	}

	for _, r := range rows {
		reason := deliveryReason(
			channels,
			r.Channel,
			r.Active,
			r.Membership,
			r.Closed,
		)
		if r.Channel == models.TelegramRecipient ||
			r.Channel == models.MaxRecipient {
			issues[r.ID] = visibleIssue(
				reason,
				r.RecipientVisible && r.ChatVisible,
				r.ChatPublicID.Bytes,
				uuid.Nil,
			)
		} else {
			issues[r.ID] = visibleIssue(
				reason,
				r.RecipientVisible,
				uuid.Nil,
				r.PublicID.Bytes,
			)
		}
	}

	return issues, nil
}

// CheckDelivery проверяет исходный адрес снимка и действующий канал перед отправкой.
func (s *Store) CheckDelivery(ctx context.Context, r models.Recipient) error {
	q := sqlcgen.New(s.pool)

	channels, err := q.ActiveDeliveryBots(ctx)
	if err != nil {
		return err
	}

	var facts sqlcgen.ChatDeliveryFactsRow

	if r.Chat != nil {
		params := sqlcgen.ChatDeliveryFactsParams{
			Channel: r.Chat.ChType,
			ChatID:  r.Chat.ChatID,
		}
		if r.ThreadID != nil {
			params.ThreadID = int64(*r.ThreadID)
		}

		facts, err = q.ChatDeliveryFacts(ctx, params)
		if err != nil {
			return err
		}
	}

	if reason := deliveryReason(
		channels,
		string(r.Type),
		facts.IsActive,
		facts.Membership,
		facts.Closed,
	); reason != "" {
		return errors.New(reason)
	}

	return nil
}
