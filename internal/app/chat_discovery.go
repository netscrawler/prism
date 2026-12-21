package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"prism/internal/models"
	"prism/internal/shareddelivery"
)

type chatUpdates interface {
	Poll(context.Context, func(shareddelivery.ChatEvent) error) error
	Lookup(context.Context, int64) (shareddelivery.ChatEvent, error)
}

type chatDiscovery struct {
	channel string
	store   *shareddelivery.Store
	source  chatUpdates
	log     *slog.Logger
}

// start отключает устаревшие адреса до запуска исполнителя, включая выключенный MAX.
func (d chatDiscovery) start(
	startCtx, ctx context.Context,
	workers *sync.WaitGroup,
) error {
	if _, err := d.store.ChatsForSync(startCtx, d.channel, true); err != nil {
		return err
	}

	if d.source == nil {
		return nil
	}

	wake := make(chan struct{}, 1)
	refresh := func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	}

	workers.Go(func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()

		for {
			d.sync(ctx)

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-wake:
			}
		}
	})
	workers.Go(func() {
		d.poll(ctx, refresh)
	})

	return nil
}

func (d chatDiscovery) poll(ctx context.Context, refresh func()) {
	save := func(event shareddelivery.ChatEvent) error {
		err := d.store.ApplyChatEvent(ctx, event)
		if errors.Is(err, shareddelivery.ErrAmbiguousChatEvent) {
			refresh()

			return nil
		}

		return err
	}
	for ctx.Err() == nil {
		if err := d.source.Poll(ctx, save); err == nil {
			continue
		}

		if ctx.Err() != nil {
			return
		}

		d.log.WarnContext(
			ctx,
			"bot update stream interrupted",
			"channel",
			d.channel,
		)

		for {
			_, err := d.store.ChatsForSync(ctx, d.channel, true)
			select {
			case <-ctx.Done():
				return
			case <-time.After(8 * time.Second):
			}

			if err == nil {
				refresh()

				break
			}
		}
	}
}

func (d chatDiscovery) sync(ctx context.Context) {
	chats, err := d.store.ChatsForSync(ctx, d.channel, false)
	if err != nil {
		d.log.WarnContext(
			ctx,
			"cannot list chats for membership check",
			"channel",
			d.channel,
		)

		return
	}

	for _, chat := range chats {
		now := time.Now()
		if d.channel == models.ChatTypeTg {
			now = now.Truncate(time.Second)
		}

		req, cancel := context.WithTimeout(ctx, 10*time.Second)
		current, err := d.source.Lookup(req, chat.ChatID)

		cancel()

		if ctx.Err() != nil {
			return
		}

		if err != nil {
			current = shareddelivery.ChatEvent{Membership: "unknown"}
		}

		if !chat.MissingTitle {
			current.Title, current.Type = "", ""
		}

		current.Timestamp = now.UnixMilli()
		if err := d.store.SyncChat(ctx, chat, current); err != nil {
			d.log.WarnContext(
				ctx,
				"cannot save chat membership",
				"channel",
				d.channel,
			)
		}
	}
}
