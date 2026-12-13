package service

import (
	"context"
	"log/slog"

	"support_bot/internal/delivery/telegram"
	"support_bot/internal/metrics"
	"support_bot/internal/models"
)

// AdminNotifier загружает администраторов для рассылки уведомлений.
type AdminNotifier interface {
	// AdminTelegramIDs возвращает Telegram ID администраторов, доступных для уведомления.
	AdminTelegramIDs(ctx context.Context) ([]int64, error)
}

// Notify рассылает администраторам уведомления Telegram.
type Notify struct {
	// tg отправляет сообщения через Telegram.
	tg *telegram.ChatAdaptor
	// recipients предоставляет адресатов рассылки.
	recipients AdminNotifier
	// log записывает события и ошибки Telegram-сервиса.
	log *slog.Logger
}

// NewNotify создаёт отправитель уведомлений с доступом к пользователям.
func NewNotify(tg *telegram.ChatAdaptor,
	recipients AdminNotifier,
	log *slog.Logger,
) *Notify {
	return &Notify{tg: tg, recipients: recipients, log: log}
}

// SendAdminNotify отправляет сообщение всем администраторам.
func (n *Notify) SendAdminNotify(ctx context.Context, msg string) {
	ids, err := n.recipients.AdminTelegramIDs(ctx)
	if err != nil {
		n.log.ErrorContext(
			ctx,
			"unable to get admin telegram ids",
			slog.Any("error", err),
		)

		return
	}

	if len(ids) == 0 {
		metrics.AdminNotifyUndelivered.Inc()
		// В контексте вызова могут быть данные отчёта.
		n.log.Warn("administrative Telegram notification undelivered",
			slog.String("reason", "no_eligible_admins"),
		)

		return
	}

	for _, id := range ids {
		_, err := n.tg.SendText(
			ctx,
			models.TgChat{ChatID: id},
			msg,
		)
		if err != nil {
			n.log.ErrorContext(
				ctx,
				"failed to send admin notify",
				slog.Int64("chat_id", id),
				slog.Any("error", err),
			)
		}
	}
}
