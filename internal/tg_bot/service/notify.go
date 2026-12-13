package service

import (
	"context"
	"log/slog"

	"support_bot/internal/delivery/telegram"
	"support_bot/internal/models"
)

// AdminNotifier загружает администраторов для рассылки уведомлений.
type AdminNotifier interface {
	// GetAllAdmins возвращает всех администраторов, доступных для уведомления.
	GetAllAdmins(ctx context.Context) ([]models.User, error)
}

// Notify рассылает администраторам уведомления Telegram.
type Notify struct {
	// tg отправляет сообщения через Telegram.
	tg *telegram.ChatAdaptor
	// user предоставляет данные администраторов для рассылки.
	user AdminNotifier
	// log записывает события и ошибки Telegram-сервиса.
	log *slog.Logger
}

// NewNotify создаёт отправитель уведомлений с доступом к пользователям.
func NewNotify(tg *telegram.ChatAdaptor,
	user AdminNotifier,
	log *slog.Logger,
) *Notify {
	return &Notify{tg: tg, user: user, log: log}
}

// SendAdminNotify отправляет сообщение всем администраторам.
func (n *Notify) SendAdminNotify(ctx context.Context, msg string) {
	admins, err := n.user.GetAllAdmins(ctx)
	if err != nil {
		n.log.ErrorContext(
			ctx,
			"unable to get all admins",
			slog.Any("error", err),
		)

		return
	}

	if len(admins) == 0 {
		n.log.ErrorContext(ctx, "admins not found")

		return
	}

	for _, admin := range admins {
		_, err := n.tg.SendText(
			ctx,
			models.TgChat{ChatID: admin.TelegramID},
			msg,
		)
		if err != nil {
			n.log.ErrorContext(
				ctx,
				"failed to send admin notify",
				slog.Any("admin", admin),
				slog.Any("error", err),
			)
		}
	}
}
