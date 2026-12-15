package runqueue

import "support_bot/internal/models"

// BotSnapshot сохраняет параметры запуска, выбранные в Telegram.
type BotSnapshot struct {
	Period models.PeriodName `json:"period,omitempty"`
	ChatID *int64            `json:"telegram_chat_id,omitempty"`
}
