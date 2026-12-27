package app

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"prism/internal/models"
	"prism/internal/shareddelivery"
	"prism/internal/testpostgres"

	"github.com/stretchr/testify/require"
)

type testLookup func(context.Context, int64) (shareddelivery.ChatEvent, error)

func (lookup testLookup) Lookup(
	ctx context.Context,
	id int64,
) (shareddelivery.ChatEvent, error) {
	return lookup(ctx, id)
}

func (testLookup) Poll(
	ctx context.Context,
	_ func(shareddelivery.ChatEvent) error,
) error {
	<-ctx.Done()

	return ctx.Err()
}

func TestPostgresChatDiscovery(t *testing.T) {
	t.Parallel()

	for _, channel := range []string{models.ChatTypeTg, models.ChatTypeMax} {
		t.Run(channel, func(t *testing.T) {
			t.Parallel()

			db := testpostgres.NewPool(t, "../../migrations/init.sql")
			_, setupErr := db.Exec(
				t.Context(),
				`insert into integration_settings(channel,active) values ('telegram','{"enabled":true,"bot_id":"1"}'),('max','{"enabled":true,"bot_id":"2"}')`,
			)
			require.NoError(t, setupErr)

			store := shareddelivery.NewStore(db)
			ctx := t.Context()
			event := shareddelivery.ChatEvent{
				ChatID: -1009007199254740993, Channel: channel, Type: "group",
				Title: "Склад", Membership: "member", Timestamp: 1,
			}
			require.NoError(t, store.ApplyChatEvent(ctx, event))

			_, err := db.Exec(ctx, "update chats set is_active = true")
			require.NoError(t, err)

			allowed := func() error {
				return store.CheckDelivery(
					ctx,
					models.Recipient{
						Type: models.RecipientType(channel),
						Chat: &models.Chat{
							ChType: channel,
							ChatID: event.ChatID,
						},
					},
				)
			}
			require.NoError(t, allowed())

			// До ответа платформы участию из предыдущего процесса доверять нельзя.
			source := chatDiscovery{
				channel: channel,
				store:   store,
				log:     slog.Default(),
				check:   func(ctx context.Context) error { return ctx.Err() },
			}

			require.NoError(t, source.prepare(ctx))
			require.Error(t, allowed())

			source.source = testLookup(
				func(context.Context, int64) (shareddelivery.ChatEvent, error) {
					return event, nil
				},
			)
			source.check = func(context.Context) error { return errors.New("lease lost") }
			require.NoError(t, source.prepare(ctx))
			require.Error(t, allowed())
			require.Len(t, source.pending, 1)
			source.syncPending(ctx)
			require.Error(t, allowed())

			source.check = func(ctx context.Context) error { return ctx.Err() }
			source.syncPending(ctx)
			require.NoError(t, allowed())

			source.source = testLookup(
				func(context.Context, int64) (shareddelivery.ChatEvent, error) {
					return shareddelivery.ChatEvent{}, errors.New(
						"connection failed",
					)
				},
			)
			source.sync(ctx)
			require.Error(t, allowed())

			source.source = testLookup(
				func(ctx context.Context, id int64) (shareddelivery.ChatEvent, error) {
					require.Equal(t, event.ChatID, id)

					left := event

					left.Membership = "left"
					left.Timestamp = time.Now().Add(time.Second).UnixMilli()
					require.NoError(t, store.ApplyChatEvent(ctx, left))

					return event, nil
				},
			)
			source.sync(ctx)

			var actual string

			require.NoError(
				t,
				db.QueryRow(ctx, "select membership from chats").Scan(&actual),
			)
			require.Equal(t, "left", actual)
		})
	}
}

func TestPostgresFirstSyncContinuesAfterLookupTimeout(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	_, setupErr := pool.Exec(
		t.Context(),
		`insert into integration_settings(channel,active) values ('telegram','{"enabled":true,"bot_id":"1"}'),('max','{"enabled":true,"bot_id":"2"}')`,
	)
	require.NoError(t, setupErr)

	store := shareddelivery.NewStore(pool)
	ctx := t.Context()
	_, err := pool.Exec(
		ctx,
		`insert into chats(public_id,chat_id,type,ch_type,is_active,membership) values
        ('00000000-0000-0000-0000-000000000001',1,'group','tg',true,'member'),
        ('00000000-0000-0000-0000-000000000002',2,'group','tg',true,'member')`,
	)
	require.NoError(t, err)

	discovery := chatDiscovery{
		channel: models.ChatTypeTg,
		store:   store,
		log:     slog.Default(),
		check:   func(ctx context.Context) error { return ctx.Err() },
		source: testLookup(
			func(_ context.Context, id int64) (shareddelivery.ChatEvent, error) {
				if id == 1 {
					return shareddelivery.ChatEvent{}, context.DeadlineExceeded
				}

				return shareddelivery.ChatEvent{Membership: "member"}, nil
			},
		),
	}
	require.NoError(t, discovery.prepare(ctx))

	allowed := func(id int64) error {
		return store.CheckDelivery(
			ctx,
			models.Recipient{
				Type: models.TelegramRecipient,
				Chat: &models.Chat{ChType: models.ChatTypeTg, ChatID: id},
			},
		)
	}
	require.Error(t, allowed(2))
	discovery.syncPending(ctx)
	require.Error(t, allowed(1))
	require.NoError(t, allowed(2))
}
