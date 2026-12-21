package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"prism/internal/config"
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

func TestDisabledMax(t *testing.T) {
	t.Parallel()

	bot, err := newMaxBot(t.Context(), &config.Config{}, nil)
	require.NoError(t, err)
	require.Nil(t, bot)
}

func TestPostgresChatDiscovery(t *testing.T) {
	t.Parallel()

	for _, channel := range []string{models.ChatTypeTg, models.ChatTypeMax} {
		t.Run(channel, func(t *testing.T) {
			t.Parallel()

			db := testpostgres.NewPool(t, "../../migrations/init.sql")
			store := shareddelivery.NewStore(db)
			ctx := t.Context()
			event := shareddelivery.ChatEvent{
				ChatID: -1009007199254740993, Channel: channel, Type: "group",
				Title: "Склад", Membership: "member", Timestamp: 1,
			}
			require.NoError(t, store.ApplyChatEvent(ctx, event))

			_, err := db.Exec(ctx, "update chats set is_active = true")
			require.NoError(t, err)

			allowed := func() error { return store.CheckChat(ctx, channel, event.ChatID) }
			require.NoError(t, allowed())

			// До ответа платформы участию из предыдущего процесса доверять нельзя.
			source := chatDiscovery{
				channel: channel,
				store:   store,
				log:     slog.Default(),
			}

			var workers sync.WaitGroup

			require.NoError(t, source.start(ctx, ctx, &workers))
			workers.Wait()
			require.Error(t, allowed())

			source.source = testLookup(
				func(context.Context, int64) (shareddelivery.ChatEvent, error) {
					return event, nil
				},
			)
			source.sync(ctx)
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
