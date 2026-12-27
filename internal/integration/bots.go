package integration

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	maxbot "prism/internal/max_bot"
	"prism/internal/pkg/secret"
	"prism/internal/runlog"
	tgbot "prism/internal/tg_bot"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	"github.com/mymmrac/telego"
)

// Bots объединяет рабочие клиенты с проверенными настройками той же версии.
type Bots struct {
	Telegram       *telego.Bot
	Max            *maxcli.Api
	TelegramConfig tgbot.Config
	MaxConfig      maxbot.Config
	Alerts         runlog.AlertsConfig
	Username       string
}

var botName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{4,31}$`)

func botURL(raw string, proxy, allowPath bool) (string, error) {
	if raw == "" {
		return "", nil
	}

	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" ||
		(!allowPath && u.Path != "" && u.Path != "/") ||
		(!proxy && u.User != nil) ||
		(u.Scheme != "https" && u.Scheme != "http" &&
			(!proxy || u.Scheme != "socks5" && u.Scheme != "socks5h")) {
		return "", ErrInvalid
	}

	u.User = nil
	u.Path, u.RawPath = "", ""

	return strings.TrimSuffix(u.String(), "/"), nil
}

func pollDuration(raw string) (time.Duration, error) {
	if raw == "" {
		return 30 * time.Second, nil
	}

	poll, err := time.ParseDuration(raw)
	if err != nil || poll < time.Second || poll > time.Minute ||
		poll%time.Second != 0 {
		return 0, ErrInvalid
	}

	return poll, nil
}

func (in Input) botSettings(channel string) (Settings, error) {
	if in.Enabled == nil || !*in.Enabled || in.Host != "" || in.Port != "" ||
		in.Email != "" ||
		in.Address != "" ||
		in.User != "" ||
		in.Domain != "" ||
		in.Share != "" ||
		in.Password != "" ||
		strings.ContainsAny(in.Token, "\x00\r\n") {
		return Settings{}, ErrInvalid
	}

	telegram := channel == channelTelegram
	if !telegram && (in.Proxy != "" || in.ChatID != "" || in.ThreadID != 0) {
		return Settings{}, ErrInvalid
	}

	if in.ChatID != "" {
		id, err := strconv.ParseInt(in.ChatID, 10, 64)
		if err != nil || strconv.FormatInt(id, 10) != in.ChatID {
			return Settings{}, ErrInvalid
		}

		if id == 0 {
			in.ChatID = ""
		}
	}

	if in.ThreadID < 0 || in.ThreadID > 2147483647 ||
		(in.ThreadID != 0 && in.ChatID == "") {
		return Settings{}, ErrInvalid
	}

	poll, err := pollDuration(in.BotPoll)
	if err != nil {
		return Settings{}, err
	}

	api, err := botURL(in.APIProxy, false, telegram)
	if err != nil {
		return Settings{}, err
	}

	proxy, err := botURL(in.Proxy, true, false)
	if err != nil {
		return Settings{}, err
	}

	return Settings{
		Enabled:  true,
		HasToken: true,
		APIProxy: api,
		Proxy:    proxy,
		BotPoll:  poll.String(),
		ChatID:   in.ChatID,
		ThreadID: in.ThreadID,
		BotID:    in.BotID,
	}, nil
}

func (s *Service) prepareBot(
	ctx context.Context,
	channel string,
	base version,
	in Input,
	save bool,
) (version, error) {
	if in.Enabled != nil && !*in.Enabled {
		if in != (Input{Enabled: in.Enabled}) {
			return version{}, ErrInvalid
		}

		return version{}, nil
	}

	if save != (in.BotID != "") {
		return version{}, ErrInvalid
	}

	cfg, err := in.botSettings(channel)
	if err != nil {
		return version{}, err
	}

	if save {
		id, parseErr := strconv.ParseInt(in.BotID, 10, 64)
		if parseErr != nil || id <= 0 || strconv.FormatInt(id, 10) != in.BotID {
			return version{}, ErrInvalid
		}
	}

	if s.cipher == nil {
		return version{}, ErrKey
	}

	// Не передаём ни прежний токен, ни учётные данные прокси новому назначению.
	credentials := in.botCredentials()
	if in.Token == "" {
		if !base.Enabled || base.APIProxy != cfg.APIProxy ||
			base.Proxy != cfg.Proxy ||
			strings.TrimSuffix(in.APIProxy, "/") != cfg.APIProxy ||
			strings.TrimSuffix(in.Proxy, "/") != cfg.Proxy {
			return version{}, ErrPasswordRequired
		}

		credentials, err = s.decrypt(channel, base)
		if err != nil {
			return version{}, err
		}
	}

	if probeErr := (&Bots{}).open(
		ctx,
		channel,
		&cfg,
		credentials,
	); probeErr != nil {
		return version{}, probeErr
	}

	return s.encrypt(channel, cfg, credentials.Value())
}

// Токен, прокси с учётными данными и путь API хранятся только зашифрованными.
// В URL и токене нулевой байт запрещён.
func (in Input) botCredentials() secret.String {
	return secret.String(
		strings.Join(
			[]string{in.Token, in.Proxy, strings.TrimSuffix(in.APIProxy, "/")},
			"\x00",
		),
	)
}

// open не запускает обработчики и публикует клиента только после сверки ID.
func (b *Bots) open(
	ctx context.Context,
	channel string,
	cfg *Settings,
	credentials secret.String,
) error {
	token, urls, _ := strings.Cut(credentials.Value(), "\x00")
	proxy, api, _ := strings.Cut(urls, "\x00")

	poll, err := pollDuration(cfg.BotPoll)
	if err != nil {
		return ErrInvalid
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)

	defer cancel()

	var (
		id   int64
		name string
		tg   *telego.Bot
		mx   *maxcli.Api
	)

	tgCfg := tgbot.Config{
		TelegramToken: secret.String(token),
		APIProxy:      secret.String(api),
		Proxy:         secret.String(proxy),
		BotPoll:       poll,
	}
	maxCfg := maxbot.Config{
		Enabled:  true,
		Token:    secret.String(token),
		APIProxy: secret.String(api),
		BotPoll:  poll,
	}

	if channel == channelTelegram {
		tg, id, name, err = tgbot.Open(ctx, tgCfg)
	} else {
		mx, id, name, err = maxbot.Open(ctx, maxCfg)
	}

	verified := strconv.FormatInt(id, 10)
	if err != nil || id <= 0 || cfg.BotID != "" && cfg.BotID != verified {
		return ErrCheck
	}

	if !botName.MatchString(name) || name == token {
		name = ""
	}

	cfg.BotID, cfg.BotUsername = verified, name
	if channel == channelTelegram {
		if cfg.ChatID != "" {
			b.Alerts.ChatID, err = strconv.ParseInt(cfg.ChatID, 10, 64)
			if err != nil {
				return ErrInvalid
			}
		}

		b.Alerts.ThreadID = cfg.ThreadID
		b.Telegram, b.TelegramConfig, b.Username = tg, tgCfg, name
	} else {
		b.Max, b.MaxConfig = mx, maxCfg
	}

	return nil
}
