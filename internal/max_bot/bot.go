// Package maxbot обрабатывает команды и сообщения бота Max.
package maxbot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
)

// New создаёт клиент бота Max с настройками опроса событий.
func New(
	ctx context.Context,
	cfg Config,
	log *slog.Logger,
) (*maxcli.Api, error) {
	// В SDK таймаут HTTP совпадает с периодом long polling и обрывает пустые ответы.
	opts := []maxcli.Opt{maxcli.WithHTTPClient(&http.Client{
		Timeout:       max(30*time.Second, cfg.BotPoll) + 10*time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})}

	l := log.WithGroup("max")

	if cfg.BotPoll != 0 {
		l.InfoContext(
			ctx,
			"setting bot poll to ",
			slog.Any("poll", cfg.BotPoll),
		)

		opts = append(opts, maxcli.WithPollingTimeout(cfg.BotPoll))
	}

	if cfg.APIProxy != "" {
		l.InfoContext(
			ctx,
			"api proxy from config not empty, creating bot with base url",
			slog.Any("url", cfg.APIProxy),
		)

		opts = append(opts, maxcli.WithBaseURL(cfg.APIProxy))
	}

	api, err := maxcli.NewApi(cfg.Token.Value(), opts...)
	if err != nil {
		return nil, fmt.Errorf("create max api: %w", err)
	}

	info, err := api.Bots.GetMyInfo(ctx)
	if err != nil {
		l.ErrorContext(
			ctx,
			"creating bot: getting bot info",
			slog.Any("error", err),
		)

		return nil, fmt.Errorf("creating bot: get bot info: %w", err)
	}

	l.InfoContext(
		ctx,
		"logged as",
		slog.Group(
			"bot",
			slog.Any("user_id", info.UserID),
			slog.Any("username", info.Username),
			slog.Any("first_name", info.FirstName),
		),
	)

	return api, nil
}
