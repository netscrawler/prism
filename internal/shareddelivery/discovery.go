package shareddelivery

import (
	"context"
	"errors"
	"time"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ChatEvent описывает участие бота по данным платформы, Timestamp в миллисекундах Unix.
type ChatEvent struct {
	Channel    string
	ChatID     int64
	Title      string
	Type       string
	Membership string
	Timestamp  int64
	UpdateID   int64
	// Added отличает исходное bot_added от результата запроса сведений о чате MAX.
	Added bool
}

// ChatSync привязывает ответ платформы к состоянию чата в начале сверки.
type ChatSync struct {
	MissingTitle bool
	Channel      string
	ChatID       int64
	Membership   string
	id           int32
	revision     int64
	epoch        int64
}

const (
	membershipMember = "member"
	// Сверка не получает порядковый номер события от платформы.
	syncEventID = -1
)

// ErrAmbiguousChatEvent требует сверить противоречивые события с платформой.
var ErrAmbiguousChatEvent = errors.New("conflicting bot membership events")

// CheckChat проверяет разрешение и участие по исходному адресу, в том числе для старого снимка.
func (s *Store) CheckChat(ctx context.Context, channel string, id int64) error {
	allowed, err := sqlcgen.New(s.pool).
		CanDeliverToChat(ctx, sqlcgen.CanDeliverToChatParams{
			ChType: channel, ChatID: id,
		})
	if err != nil {
		return err
	}

	if !allowed {
		return errors.New("chat delivery not permitted")
	}

	return nil
}

// ApplyChatEvent сохраняет событие и его порядок атомарно с аудитом.
func (s *Store) ApplyChatEvent(ctx context.Context, event ChatEvent) error {
	if !validChannel(event.Channel) || event.ChatID == 0 ||
		event.Timestamp <= 0 || event.UpdateID < 0 ||
		event.Type == "" {
		return errors.New("invalid bot membership event")
	}

	ctx = audit.WithActor(
		ctx,
		audit.Actor{Method: audit.MethodBot, Login: event.Channel},
	)

	eventMembership := event.Membership
	if event.Added {
		eventMembership = membershipMember
	}

	ambiguous := false
	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		var title *string

		if event.Title != "" {
			title = &event.Title
		}

		row, err := q.InsertDiscoveredChat(
			ctx,
			sqlcgen.InsertDiscoveredChatParams{
				PublicID: publicID(
					uuid.New(),
				),
				ChType:          event.Channel,
				ChatID:          event.ChatID,
				Type:            event.Type,
				Title:           title,
				Membership:      event.Membership,
				EventTimeMs:     event.Timestamp,
				EventID:         event.UpdateID,
				EventMembership: eventMembership,
			},
		)
		if err == nil {
			chat := fromChat(row)

			return writeAudit(
				ctx,
				q,
				Chat,
				"create",
				chat.ID,
				nil,
				&chat.Entity,
				[]Report{},
			)
		}

		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		row, err = q.LockDiscoveredChat(
			ctx,
			sqlcgen.LockDiscoveredChatParams{
				ChType: event.Channel,
				ChatID: event.ChatID,
			},
		)
		if err != nil {
			return err
		}

		if event.Timestamp < row.EventTimeMs ||
			(event.Timestamp == row.EventTimeMs && event.UpdateID < row.EventID) {
			return nil
		}

		if event.Timestamp == row.EventTimeMs &&
			(event.UpdateID == row.EventID || row.EventID == syncEventID) {
			if eventMembership == row.EventMembership {
				return nil
			}

			ambiguous = true
			event = ChatEvent{Membership: "unknown"}
		} else {
			row.EventTimeMs = event.Timestamp
			row.EventID = event.UpdateID
			row.EventMembership = eventMembership
		}

		return saveMembership(ctx, q, &row, event)
	})

	if err == nil && ambiguous {
		return ErrAmbiguousChatEvent
	}

	return err
}

// ChatsForSync при старте и пропусках приостанавливает доставку до подтверждения участия.
func (s *Store) ChatsForSync(
	ctx context.Context,
	channel string,
	invalidate bool,
) ([]ChatSync, error) {
	var chats []ChatSync

	ctx = audit.WithActor(
		ctx,
		audit.Actor{Method: audit.MethodSystem, Login: channel},
	)

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		rows, err := q.ChatsForSync(ctx, channel)
		if err != nil {
			return err
		}

		now := time.Now()
		if channel == models.ChatTypeTg {
			now = now.Truncate(time.Second)
		}

		for _, row := range rows {
			if invalidate {
				// Не разрешать старому событию из очереди восстановить участие до первой сверки.
				recordSync(&row, now.UnixMilli(), "unknown")

				if err := saveMembership(
					ctx,
					q,
					&row,
					ChatEvent{Membership: "unknown"},
				); err != nil {
					return err
				}
			}

			chats = append(
				chats,
				ChatSync{
					MissingTitle: row.Title == nil || *row.Title == "",
					Channel:      row.ChType,
					ChatID:       row.ChatID,
					Membership:   row.Membership,
					id:           row.ID,
					revision:     row.Revision,
					epoch:        row.MembershipEpoch,
				},
			)
		}

		return nil
	})

	return chats, err
}

// SyncChat игнорирует запоздалый ответ, если чат изменился за время запроса к платформе.
func (s *Store) SyncChat(
	ctx context.Context,
	original ChatSync,
	current ChatEvent,
) error {
	ctx = audit.WithActor(
		ctx,
		audit.Actor{Method: audit.MethodSystem, Login: original.Channel},
	)

	return db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		row, err := q.LockDiscoveredChat(
			ctx,
			sqlcgen.LockDiscoveredChatParams{
				ChType: original.Channel,
				ChatID: original.ChatID,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if err != nil {
			return err
		}

		if row.ID != original.id || row.MembershipEpoch != original.epoch {
			return nil
		}

		if row.Revision != original.revision {
			// Администратор мог изменить название, но его правка не отменяет выход бота.
			current.Title, current.Type = "", ""
		}

		recordSync(&row, current.Timestamp, current.Membership)

		return saveMembership(ctx, q, &row, current)
	})
}

func recordSync(row *sqlcgen.Chat, timestamp int64, membership string) {
	if timestamp >= row.EventTimeMs {
		row.EventTimeMs = timestamp
		row.EventID = syncEventID
		row.EventMembership = membership
	}
}

func saveMembership(
	ctx context.Context,
	q *sqlcgen.Queries,
	row *sqlcgen.Chat,
	event ChatEvent,
) error {
	before := fromChat(*row)
	changed := row.Membership != event.Membership

	row.Membership = event.Membership

	if event.Title != "" && (row.Title == nil || *row.Title != event.Title) {
		row.Title = &event.Title
		changed = true
	}

	if event.Type != "" && row.Type != event.Type {
		row.Type = event.Type
		changed = true
	}

	if changed {
		row.Revision++
	}

	row.MembershipEpoch++

	err := q.SaveChatMembership(ctx, sqlcgen.SaveChatMembershipParams{
		ID:              row.ID,
		Title:           row.Title,
		Type:            row.Type,
		Membership:      row.Membership,
		EventTimeMs:     row.EventTimeMs,
		EventID:         row.EventID,
		EventMembership: row.EventMembership,
		Revision:        row.Revision,
	})

	if err != nil || !changed {
		return err
	}

	after := fromChat(*row)

	return writeAudit(
		ctx,
		q,
		Chat,
		"update",
		after.ID,
		&before.Entity,
		&after.Entity,
		[]Report{},
	)
}
