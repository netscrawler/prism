// Package tgbot обрабатывает обновления Telegram-бота.
package tgbot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"prism/internal/delivery/telegram"

	"github.com/mymmrac/telego"
)

// Username — публичное имя настроенного бота из GetMe.
type Username string

// NewTelegramBot создаёт Telegram-клиент с заданной конфигурацией.
func NewTelegramBot(
	ctx context.Context,
	cfg Config,
	log *slog.Logger,
) (*telego.Bot, Username, error) {
	opts := []telego.BotOption{}

	if cfg.Proxy != "" {
		log.Info(
			"proxy addr not empty, creating bot with system proxy",
			slog.Any("proxy addr", cfg.Proxy),
		)
	}

	client, err := buildHTTPClient(cfg.Proxy)
	if err != nil {
		return nil, "", err
	}

	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	opts = append(
		opts,
		telego.WithAPICaller(telegram.HTTPCaller{Client: client}),
	)

	if cfg.APIProxy != "" {
		log.Info(
			"api proxy not empty, creating bot with custom api server",
			slog.Any("api server", cfg.APIProxy),
		)

		opts = append(opts, telego.WithAPIServer(cfg.APIProxy))
	}

	opts = append(opts, telego.WithHealthCheck(ctx))

	tgBot, err := telego.NewBot(cfg.TelegramToken.Value(), opts...)
	if err != nil {
		return nil, "", fmt.Errorf("create telegram bot: %w", err)
	}

	log.InfoContext(
		ctx,
		"telegram bot authorized",
		slog.Int64("user_id", tgBot.ID()),
	)

	return tgBot, Username(tgBot.Username()), nil
}
