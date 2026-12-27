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
	check   func(context.Context) error
	pending []shareddelivery.ChatSync
}

// prepare снимает прежнее подтверждение и запоминает список для первой сверки.
func (d *chatDiscovery) prepare(ctx context.Context) error {
	chats, err := d.store.ChatsForSync(ctx, d.channel, true)
	if err != nil {
		return err
	}

	if d.source != nil {
		d.pending = chats
	}

	return nil
}

func (d *chatDiscovery) syncPending(ctx context.Context) {
	d.syncChats(ctx, d.pending)
}

func (d *chatDiscovery) start(ctx context.Context, workers *sync.WaitGroup) {
	if d.source == nil {
		return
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
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-wake:
			}

			d.sync(ctx)
		}
	})
	workers.Go(func() {
		d.poll(ctx, refresh)
	})
}

func (d *chatDiscovery) poll(ctx context.Context, refresh func()) {
	save := func(event shareddelivery.ChatEvent) error {
		if err := d.check(ctx); err != nil {
			return err
		}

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

		if ctx.Err() != nil || d.check(ctx) != nil {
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

func (d *chatDiscovery) sync(ctx context.Context) {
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

	d.syncChats(ctx, chats)
}

func (d *chatDiscovery) syncChats(
	ctx context.Context,
	chats []shareddelivery.ChatSync,
) {
	for _, chat := range chats {
		now := time.Now()
		if d.channel == models.ChatTypeTg {
			now = now.Truncate(time.Second)
		}

		req, cancel := context.WithTimeout(ctx, 10*time.Second)
		current, err := d.source.Lookup(req, chat.ChatID)

		cancel()

		if ctx.Err() != nil || d.check(ctx) != nil {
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
