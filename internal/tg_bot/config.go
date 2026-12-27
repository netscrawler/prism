package tgbot

import (
	"time"

	"prism/internal/pkg/secret"
)

// Config содержит параметры подключения и опроса Telegram-бота.
type Config struct {
	// TelegramToken содержит токен доступа к Telegram Bot API.
	TelegramToken secret.String `comment:"Токен Telegram от @BotFather для первичного переноса." env:"PRISM_TELEGRAM_TOKEN" yaml:"telegram_token"`
	// BotPoll задаёт параметры опроса обновлений Telegram.
	BotPoll time.Duration `comment:"BotPoll — интервал long-polling запросов к Telegram API." env:"PRISM_TELEGRAM_BOT_POLL_TIMEOUT" env-default:"30s" yaml:"bot_poll"`
	// Proxy задаёт прокси для соединения с Telegram.
	Proxy secret.String `env:"PRISM_PROXY" yaml:"proxy"`
	// APIProxy задаёт адрес прокси Bot API.
	APIProxy secret.String `end:"API_PROXY" yaml:"api_proxy"`
}
