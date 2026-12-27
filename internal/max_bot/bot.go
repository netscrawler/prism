// Package maxbot обрабатывает команды и сообщения бота Max.
package maxbot

import (
	"context"
	"errors"
	"net/http"
	"time"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
)

var errBot = errors.New("cannot verify MAX bot")

// Open проверяет бота через /me без запуска опроса.
func Open(ctx context.Context, cfg Config) (*maxcli.Api, int64, string, error) {
	// В SDK таймаут HTTP совпадает с периодом long polling и обрывает пустые ответы.
	opts := []maxcli.Opt{maxcli.WithHTTPClient(&http.Client{
		Timeout:       max(30*time.Second, cfg.BotPoll) + 10*time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	})}

	if cfg.BotPoll != 0 {
		opts = append(opts, maxcli.WithPollingTimeout(cfg.BotPoll))
	}

	if cfg.APIProxy != "" {
		opts = append(opts, maxcli.WithBaseURL(cfg.APIProxy.Value()))
	}

	api, err := maxcli.NewApi(cfg.Token.Value(), opts...)
	if err != nil {
		return nil, 0, "", errBot
	}

	info, err := api.Bots.GetMyInfo(ctx)
	if err != nil || info.UserID <= 0 || !info.IsBot {
		return nil, 0, "", errBot
	}

	return api, info.UserID, info.Username, nil
}
