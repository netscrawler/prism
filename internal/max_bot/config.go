package maxbot

import (
	"time"

	"prism/internal/pkg/secret"
)

// Config хранит настройки подключения и доставки.
type Config struct {
	// Token задаёт токен бота Max.
	Token secret.String `comment:"Телеграмм токен бота полученный на платформе." env:"PRISM_MAX_TOKEN" yaml:"max_token"`
	// CleanUpTime задаёт время удаления устаревших сообщений.
	CleanUpTime time.Duration `comment:"CleanUpTime — интервал очистки временных данных бота\n(кэш, состояния диалогов, временные сообщения и т.п.)." env:"PRISM_MAX_CLEAN_UP_TIME" env-default:"10m" yaml:"clean_up_time"`
	// BotPoll задаёт параметры опроса событий бота.
	BotPoll time.Duration `comment:"BotPoll — интервал long-polling запросов к Max API." env:"PRISM_MAX_BOT_POLL_TIMEOUT" env-default:"30s" yaml:"bot_poll"`
	// APIProxy задаёт прокси для API Max.
	APIProxy secret.String `end:"API_PROXY" yaml:"api_proxy"`
	// Enabled включает личный кабинет.
	Enabled bool `comment:"Флаг активации бота, false по умолчанию. Отвечает за то включать бота или нет" env:"PRISM_MAX_ENABLED" yaml:"max_enabled"`
}
