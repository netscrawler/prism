// Package tgbot обрабатывает обновления Telegram-бота.
package tgbot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"

	"prism/internal/delivery/telegram"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
)

// Username — публичное имя настроенного бота из GetMe.
type Username string

// NewTelegramBot создаёт Telegram-клиент и обработчик входящих обновлений с заданной конфигурацией.
func NewTelegramBot(
	ctx context.Context,
	cfg Config,
	log *slog.Logger,
) (*telego.Bot, *th.BotHandler, Username, error) {
	opts := []telego.BotOption{}

	if cfg.Proxy != "" {
		log.Info(
			"proxy addr not empty, creating bot with system proxy",
			slog.Any("proxy addr", cfg.Proxy),
		)
	}

	client, err := buildHTTPClient(cfg.Proxy)
	if err != nil {
		return nil, nil, "", err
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

	tgBot, err := telego.NewBot(cfg.TelegramToken.Value(), opts...)
	if err != nil {
		return nil, nil, "", fmt.Errorf("create telegram bot: %w", err)
	}

	botUser, err := tgBot.GetMe(ctx)
	if err != nil {
		return tgBot, nil, "", fmt.Errorf("get bot user: %w", err)
	}

	log.InfoContext(
		ctx,
		"telegram bot authorized as",
		slog.Any("user", botUser),
	)

	updates, err := tgBot.UpdatesViaLongPolling(ctx, nil)
	if err != nil {
		return tgBot, nil, "", fmt.Errorf("long polling: %w", err)
	}

	bh, err := th.NewBotHandler(tgBot, updates)
	if err != nil {
		return tgBot, nil, "", fmt.Errorf("bot handler: %w", err)
	}

	var username Username

	if botUser != nil && botUser.IsBot {
		username = Username(botUser.Username)
	}

	return tgBot, bh, username, nil
}
