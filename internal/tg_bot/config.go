package tgbot

import (
	"time"

	"support_bot/internal/pkg/secret"
)

// Config содержит параметры подключения и опроса Telegram-бота.
type Config struct {
	// TelegramToken содержит токен доступа к Telegram Bot API.
	TelegramToken secret.String `comment:"Телеграмм токен бота полученый от @BotFather\nОбязателен для запуска бота." env:"TELEGRAM_TOKEN" yaml:"telegram_token"`
	// CleanUpTime задаёт срок хранения состояния диалога.
	CleanUpTime time.Duration `comment:"CleanUpTime — интервал очистки временных данных бота\n(кэш, состояния диалогов, временные сообщения и т.п.)." env:"TELEGRAM_CLEAN_UP_TIME" env-default:"10m" yaml:"clean_up_time"`
	// BotPoll задаёт параметры опроса обновлений Telegram.
	BotPoll time.Duration `comment:"BotPoll — интервал long-polling запросов к Telegram API." env:"TELEGRAM_BOT_POLL_TIMEOUT" env-default:"30s" yaml:"bot_poll"`
	// Proxy задаёт прокси для соединения с Telegram.
	Proxy string `env:"PROXY" yaml:"proxy"`
	// APIProxy задаёт адрес прокси Bot API.
	APIProxy string `end:"API_PROXY" yaml:"api_proxy"`
}
