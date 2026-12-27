// Package tgbot обрабатывает обновления Telegram-бота.
package tgbot

import (
	"context"
	"errors"
	"net/http"
	"time"

	"prism/internal/delivery/telegram"

	"github.com/mymmrac/telego"
)

var errBot = errors.New("cannot verify Telegram bot")

// Open проверяет бота через getMe без запуска опроса.
func Open(ctx context.Context, cfg Config) (*telego.Bot, int64, string, error) {
	client, err := buildHTTPClient(cfg.Proxy.Value())
	if err != nil {
		return nil, 0, "", errBot
	}

	client.Timeout = max(30*time.Second, cfg.BotPoll+10*time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	opts := []telego.BotOption{
		telego.WithDiscardLogger(),
		telego.WithAPICaller(telegram.HTTPCaller{Client: client}),
	}

	if cfg.APIProxy != "" {
		opts = append(opts, telego.WithAPIServer(cfg.APIProxy.Value()))
	}

	opts = append(opts, telego.WithHealthCheck(ctx))

	bot, err := telego.NewBot(cfg.TelegramToken.Value(), opts...)
	if err != nil || bot.ID() <= 0 {
		return nil, 0, "", errBot
	}

	id, name := bot.ID(), bot.Username()

	return bot, id, name, nil
}
