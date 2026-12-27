package integration

import (
	"context"

	"prism/internal/models"

	"github.com/jackc/pgx/v5"
)

// resetBot снимает доверие к прежнему боту в транзакции применения настроек.
func resetBot(ctx context.Context, tx pgx.Tx, channel string) error {
	if channel == channelTelegram {
		// Пока фиксируем очередь и снимаем привязки, не допускаем ручной перепривязки.
		_, err := tx.Exec(ctx, `
			lock table accounts in share row exclusive mode;
			insert into telegram_queued_deliveries(run_id)
			select r.id
			from runs r join accounts a on a.id = r.author_id
			where r.state = 'queued' and r.snapshot->>'telegram_chat_id' = a.telegram_id::text
			on conflict do nothing;

			update accounts set telegram_id = null, revision = revision + 1 where telegram_id is not null;
			delete from telegram_link_codes;
			delete from telegram_topics`)
		if err != nil {
			return err
		}

		channel = models.ChatTypeTg
	}

	_, err := tx.Exec(ctx, `
		update chats set membership = 'unknown', membership_epoch = membership_epoch + 1,
		    event_time_ms = 0, event_id = 0, event_membership = 'unknown', revision = revision + 1
		where ch_type = $1`, channel)

	return err
}
