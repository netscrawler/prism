package runlog

import (
	"context"

	"support_bot/internal/models"
)

// Alerter отправляет текст уведомления о смене состояния отчёта.
type Alerter interface {
	// Alert отправляет текст уведомления о состоянии отчёта.
	Alert(ctx context.Context, text string) error
}

// TextSender доставляет уведомление в чат Telegram.
type TextSender interface {
	// SendText отправляет текст уведомления в чат Telegram.
	SendText(
		ctx context.Context,
		rcpt models.TgChat,
		s string,
	) (*models.SentMessage, error)
}

// AdminNotifier рассылает уведомление администраторам.
type AdminNotifier interface {
	// SendAdminNotify рассылает текст уведомления администраторам.
	SendAdminNotify(ctx context.Context, msg string)
}

// tgAlerter доставляет уведомления в настроенный чат или администраторам.
type tgAlerter struct {
	// cfg содержит настройки уведомлений или срока хранения.
	cfg AlertsConfig
	// tg отправляет уведомления в Telegram.
	tg TextSender
	// admins рассылает уведомления администраторам.
	admins AdminNotifier
}

// NewTgAlerter шлёт в alerts.chat_id, а если он не задан — всем админам в личку.
func NewTgAlerter(
	cfg AlertsConfig,
	tg TextSender,
	admins AdminNotifier,
) Alerter {
	return &tgAlerter{cfg: cfg, tg: tg, admins: admins}
}

// Alert отправляет уведомление в чат, а при отсутствии чата администраторам.
func (a *tgAlerter) Alert(ctx context.Context, text string) error {
	if a.cfg.ChatID != 0 {
		_, err := a.tg.SendText(
			ctx,
			models.TgChat{ChatID: a.cfg.ChatID, ThreadID: a.cfg.ThreadID},
			text,
		)

		return err
	}

	a.admins.SendAdminNotify(ctx, text)

	return nil
}
