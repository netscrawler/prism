package shareddelivery

import (
	"context"
	"errors"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Topic представляет известную тему одного чата Telegram.
type Topic struct {
	ThreadID int32  `json:"thread_id"`
	Name     string `json:"name"`
	Closed   bool   `json:"closed"`
}

// TopicEvent меняет только переданные поля темы. Timestamp задан в секундах Unix.
type TopicEvent struct {
	ChatID    int64
	ThreadID  int32
	Name      string
	Closed    *bool
	Timestamp int64
	UpdateID  int64
}

// ErrTopicPending запрещает повторять создание, исход которого ещё не известен.
var ErrTopicPending = errors.New("telegram topic creation pending")

// ApplyTopic применяет служебное сообщение Telegram.
func (s *Store) ApplyTopic(ctx context.Context, event TopicEvent) error {
	return applyTopic(ctx, sqlcgen.New(s.pool), event)
}

// RegisterTopic регистрирует тему по ручной команде /topic.
func (s *Store) RegisterTopic(ctx context.Context, event TopicEvent) error {
	return db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermManageDelivery,
		); err != nil {
			return err
		}

		chat, err := q.LockDiscoveredChat(
			ctx,
			sqlcgen.LockDiscoveredChatParams{
				ChType: string(models.TelegramRecipient),
				ChatID: event.ChatID,
			},
		)
		if err != nil {
			return notFound(err)
		}

		id := uuid.UUID(chat.PublicID.Bytes)
		if _, err = q.LockChat(ctx, chat.PublicID); err != nil {
			return notFound(err)
		}

		if _, err = checkWrite(ctx, q, Chat, id, false); err != nil {
			return err
		}

		if err := applyTopic(ctx, q, event); err != nil {
			return err
		}

		return audit.Write(
			ctx,
			q,
			audit.Event{
				Action:     "chat.topic_register",
				ObjectType: "chat",
				ObjectKey:  id.String(),
				Result:     audit.ResultSuccess,
				Details:    map[string]any{"thread_id": event.ThreadID},
			},
		)
	})
}

func applyTopic(
	ctx context.Context,
	q *sqlcgen.Queries,
	event TopicEvent,
) error {
	if event.ChatID == 0 || event.ThreadID <= 0 || event.Timestamp <= 0 ||
		event.UpdateID < 0 ||
		(event.Name == "" && event.Closed == nil) {
		return errors.New("invalid telegram topic event")
	}

	params := sqlcgen.ApplyTelegramTopicParams{
		ChatID: event.ChatID, ThreadID: event.ThreadID, Name: event.Name,
		NameOrder: []int64{}, StateOrder: []int64{},
	}
	order := []int64{event.Timestamp, event.UpdateID}

	if event.Name != "" {
		params.NameOrder = order
	}

	if event.Closed != nil {
		params.Closed = *event.Closed
		params.StateOrder = order
	}

	n, err := q.ApplyTelegramTopic(ctx, params)
	if err == nil && n == 0 {
		return ErrNotFound
	}

	return err
}

// ListTopics возвращает только темы с известным именем.
func (s *Store) ListTopics(ctx context.Context, id uuid.UUID) ([]Topic, error) {
	rows, err := sqlcgen.New(s.pool).
		ListTelegramTopics(ctx, sqlcgen.ListTelegramTopicsParams{Actor: actorID(ctx), PublicID: publicID(id)})
	if err != nil {
		return nil, err
	}

	topics := make([]Topic, len(rows))
	for i, row := range rows {
		topics[i] = Topic(row)
	}

	return topics, nil
}

// LookupTopicOperation проверяет запрос до обращения к Telegram.
func (s *Store) LookupTopicOperation(
	ctx context.Context,
	actor, id uuid.UUID,
	key, name string,
) (*Topic, error) {
	row, err := sqlcgen.New(s.pool).
		GetTelegramTopicRequest(ctx, sqlcgen.GetTelegramTopicRequestParams{ActorID: publicID(actor), RequestKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil //nolint:nilnil // Ключ ещё не занят, можно проверить права бота.
	}

	if err != nil {
		return nil, err
	}

	if row.ChatPublicID != publicID(id) || row.Name != name {
		return nil, ErrKeyConflict
	}

	if row.Rejected {
		return nil, ErrTopicRejected
	}

	if row.ThreadID == nil {
		return nil, ErrTopicPending
	}

	return &Topic{ThreadID: *row.ThreadID, Name: row.Name}, nil
}

// ReserveTopic разрешает один вызов Telegram только при результате (nil, nil).
func (s *Store) ReserveTopic(
	ctx context.Context,
	actor, id uuid.UUID,
	key, name string,
) (*Topic, error) {
	var inserted int64

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermManageDelivery,
		); err != nil {
			return err
		}

		if _, err := q.LockChat(ctx, publicID(id)); err != nil {
			return notFound(err)
		}

		if _, err := checkWrite(ctx, q, Chat, id, false); err != nil {
			return err
		}

		var err error

		inserted, err = q.ReserveTelegramTopic(
			ctx,
			sqlcgen.ReserveTelegramTopicParams{
				ActorID:    publicID(actor),
				RequestKey: key,
				PublicID:   publicID(id),
				Name:       name,
			},
		)

		return err
	})

	if err != nil || inserted != 0 {
		return nil, err
	}

	result, err := s.LookupTopicOperation(ctx, actor, id, key, name)
	if result == nil && err == nil {
		return nil, ErrNotFound
	}

	return result, err
}

// ErrTopicRejected обозначает подтверждённый отказ Telegram.
var ErrTopicRejected = errors.New("telegram rejected topic creation")

// RejectTopic сохраняет отказ, чтобы повтор не вызывал Telegram.
func (s *Store) RejectTopic(
	ctx context.Context,
	actor uuid.UUID,
	key string,
) error {
	return sqlcgen.New(s.pool).
		RejectTelegramTopic(ctx, sqlcgen.RejectTelegramTopicParams{ActorID: publicID(actor), RequestKey: key})
}

// FinishTopic сохраняет результат и аудит вместе, оставляя более свежие события в справочнике.
func (s *Store) FinishTopic(
	ctx context.Context,
	actor, id uuid.UUID,
	key string,
	topic Topic,
) error {
	return db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		_, err := q.FinishTelegramTopic(
			ctx,
			sqlcgen.FinishTelegramTopicParams{
				ActorID:      publicID(actor),
				RequestKey:   key,
				ChatPublicID: publicID(id),
				ThreadID:     topic.ThreadID,
			},
		)
		if err != nil {
			return notFound(err)
		}

		return audit.Write(
			ctx,
			q,
			audit.Event{
				Action:     "chat.topic_create",
				ObjectType: "chat",
				ObjectKey:  id.String(),
				Result:     audit.ResultSuccess,
				Details:    map[string]any{"thread_id": topic.ThreadID},
			},
		)
	})
}

// TopicChat находит адрес и участие бота только для Telegram.
func (s *Store) TopicChat(
	ctx context.Context,
	id uuid.UUID,
) (int64, bool, bool, error) {
	q := sqlcgen.New(s.pool)

	actions, err := sharedActions(ctx, q, Chat, id)
	if err != nil {
		return 0, false, false, err
	}

	row, err := q.GetChat(ctx, publicID(id))
	if err != nil {
		return 0, false, false, notFound(err)
	}

	if row.ChType != string(models.TelegramRecipient) {
		return 0, false, false, ErrNotFound
	}

	return row.ChatID, row.Membership == membershipMember, actions.Edit, nil
}
