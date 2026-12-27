package shareddelivery

import (
	"testing"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresChatDiscovery(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	_, setupErr := pool.Exec(
		t.Context(),
		`insert into integration_settings(channel,active) values ('telegram','{"enabled":true,"bot_id":"1"}'),('max','{"enabled":true,"bot_id":"2"}')`,
	)
	require.NoError(t, setupErr)

	store := NewStore(pool)

	const id int64 = -1009007199254740993

	allowed := func(channel string) error {
		return store.CheckDelivery(
			ctx,
			models.Recipient{
				Type: models.RecipientType(channel),
				Chat: &models.Chat{ChType: channel, ChatID: id},
			},
		)
	}
	for _, channel := range []string{"tg", "max"} {
		event := ChatEvent{
			Channel:    channel,
			ChatID:     id,
			Title:      "Смена",
			Type:       "group",
			Membership: "member",
			Timestamp:  100,
			Added:      channel == "max",
		}
		require.NoError(t, store.ApplyChatEvent(ctx, event))
		require.NoError(t, store.ApplyChatEvent(ctx, event))

		if event.Added {
			event.Membership = "unknown"
			require.NoError(t, store.ApplyChatEvent(ctx, event))
		}

		require.Error(t, allowed(channel))
	}

	admin := uuid.New()
	_, adminErr := pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,password_hash)
 values ($1,'admin','Admin','local','admin','unused')`,
		admin,
	)
	require.NoError(t, adminErr)

	ctx = auth.WithPrincipal(ctx, auth.Principal{AccountID: admin})

	chats, total, err := store.List(ctx, Chat, "", 10, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, chats, 2)
	require.NotEqual(t, chats[0].ID, chats[1].ID)

	for _, chat := range chats {
		require.Equal(t, "-1009007199254740993", *chat.ChatID)
		require.EqualValues(t, 1, chat.Revision)
		require.Equal(t, "member", *chat.Membership)
		require.False(t, *chat.Active)

		channel := *chat.Channel
		enabled := channel == "tg"

		_, err = pool.Exec(
			ctx,
			"update chats set is_active=$1, description='admin' where public_id=$2",
			enabled,
			chat.ID,
		)
		require.NoError(t, err)

		_, err = pool.Exec(
			ctx,
			"insert into recipients(name,chat_id,type,public_id) select ch_type,id,ch_type,$2 from chats where public_id=$1",
			chat.ID,
			uuid.New(),
		)
		require.NoError(t, err)

		syncs, err := store.ChatsForSync(ctx, channel, false)
		require.NoError(t, err)
		require.Len(t, syncs, 1)

		leave := ChatEvent{
			Channel:    channel,
			ChatID:     id,
			Type:       "group",
			Timestamp:  200,
			Membership: "left",
		}
		require.NoError(t, store.ApplyChatEvent(ctx, leave))
		require.NoError(
			t,
			store.SyncChat(ctx, syncs[0], ChatEvent{Membership: "member"}),
		)
		require.Error(t, allowed(channel))

		store = NewStore(pool)

		join := ChatEvent{
			Channel:    channel,
			ChatID:     id,
			Type:       "group",
			Timestamp:  100,
			Membership: "member",
			Title:      "Новое",
		}
		require.NoError(t, store.ApplyChatEvent(ctx, join))

		check := func(revision int64, membership, title string) {
			t.Helper()

			row, usage, readErr := store.Get(ctx, Chat, chat.ID)
			require.NoError(t, readErr)
			require.Len(t, *usage.Recipients, 1)
			require.Equal(t, revision, row.Revision)
			require.Equal(t, membership, *row.Membership)
			require.Equal(t, title, *row.Title)
			require.Equal(t, enabled, *row.Active)
			require.Equal(t, "admin", *row.Description)
		}
		check(2, "left", "Смена")

		join.Timestamp = 300
		require.NoError(t, store.ApplyChatEvent(ctx, join))
		check(3, "member", "Новое")
		require.Equal(t, enabled, allowed(channel) == nil)

		syncs, err = store.ChatsForSync(ctx, channel, true)
		require.NoError(t, err)
		require.Error(t, allowed(channel))

		join.Timestamp = 301
		require.NoError(t, store.ApplyChatEvent(ctx, join))
		check(4, "unknown", "Новое")
		require.NoError(
			t,
			store.SyncChat(ctx, syncs[0], ChatEvent{Membership: "member"}),
		)
		check(5, "member", "Новое")

		var count int

		require.NoError(
			t,
			pool.QueryRow(ctx, "select count(*) from audit_events where object_key=$1", chat.ID.String()).
				Scan(&count),
		)
		require.Equal(t, 5, count)
	}
}

func TestPostgresChatReconciliation(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	_, setupErr := pool.Exec(
		t.Context(),
		`insert into integration_settings(channel,active) values ('telegram','{"enabled":true,"bot_id":"1"}'),('max','{"enabled":true,"bot_id":"2"}')`,
	)
	require.NoError(t, setupErr)

	store := NewStore(pool)
	event := ChatEvent{
		Channel:    "tg",
		ChatID:     -123,
		Type:       "group",
		Membership: "member",
		Timestamp:  100,
		UpdateID:   1,
	}
	require.NoError(t, store.ApplyChatEvent(ctx, event))

	allowed := func() error {
		return store.CheckDelivery(
			ctx,
			models.Recipient{
				Type: models.RecipientType(event.Channel),
				Chat: &models.Chat{ChType: event.Channel, ChatID: event.ChatID},
			},
		)
	}
	_, err := pool.Exec(ctx, "update chats set is_active=true")
	require.NoError(t, err)
	require.NoError(t, allowed())

	event.Membership = "left"
	require.ErrorIs(t, store.ApplyChatEvent(ctx, event), ErrAmbiguousChatEvent)
	require.Error(t, allowed())

	chats, err := store.ChatsForSync(ctx, event.Channel, false)
	require.NoError(t, err)
	require.Equal(t, "unknown", chats[0].Membership)
	require.NoError(
		t,
		store.SyncChat(
			ctx,
			chats[0],
			ChatEvent{Membership: "left", Timestamp: 300},
		),
	)

	event.Timestamp = 200
	event.Membership = "member"
	require.NoError(t, store.ApplyChatEvent(ctx, event))
	require.Error(t, allowed())

	event.Timestamp = 300
	require.ErrorIs(t, store.ApplyChatEvent(ctx, event), ErrAmbiguousChatEvent)
	require.Error(t, allowed())

	event.Timestamp = 400
	require.NoError(t, store.ApplyChatEvent(ctx, event))
	require.NoError(t, allowed())

	event.Membership = "left"
	event.UpdateID++
	require.NoError(t, store.ApplyChatEvent(ctx, event))
	require.Error(t, allowed())

	chats, err = store.ChatsForSync(ctx, event.Channel, false)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update chats set title='Custom',revision=revision+1",
	)
	require.NoError(t, err)
	require.NoError(
		t,
		store.SyncChat(
			ctx,
			chats[0],
			ChatEvent{Title: "Stale", Membership: "member", Timestamp: 500},
		),
	)
	require.NoError(t, allowed())

	var title string

	require.NoError(
		t,
		pool.QueryRow(ctx, "select title from chats").Scan(&title),
	)
	require.Equal(t, "Custom", title)
}
