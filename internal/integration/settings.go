// Package integration хранит настройки каналов доставки и применяет их при запуске.
package integration

import (
	"context"
	"errors"
	"net"
	"net/mail"
	"strconv"
	"strings"

	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/pkg/secret"
)

const (
	channelTelegram = "telegram"
	channelMax      = "max"
	channelSMTP     = "smtp"
	channelSMB      = "smb"
)

var (
	ErrChannel          = errors.New("unknown integration")
	ErrInvalid          = errors.New("invalid integration settings")
	ErrPasswordRequired = errors.New("password required for destination")
	ErrConflict         = errors.New("integration revision conflict")
	ErrKey              = errors.New("integration key unavailable")
	ErrCheck            = errors.New("integration check failed")
)

// Input принимает секреты только при записи или проверке.
type Input struct {
	APIProxy string `json:"api_proxy,omitempty"`
	Proxy    string `json:"proxy,omitempty"`
	BotPoll  string `json:"bot_poll,omitempty"`
	ChatID   string `json:"chat_id,omitempty"`
	ThreadID int    `json:"thread_id,omitempty"`
	BotID    string `json:"bot_id,omitempty"`
	Token    string `json:"token,omitempty"`
	Enabled  *bool  `json:"enabled"`
	Host     string `json:"host,omitempty"`
	Port     string `json:"port,omitempty"`
	Email    string `json:"email,omitempty"`
	Address  string `json:"address,omitempty"`
	User     string `json:"user,omitempty"`
	Domain   string `json:"domain,omitempty"`
	Share    string `json:"share,omitempty"`
	Password string `json:"password,omitempty"`
}

// Settings содержит только открытые поля.
type Settings struct {
	APIProxy    string `json:"api_proxy,omitempty"`
	Proxy       string `json:"proxy,omitempty"`
	BotPoll     string `json:"bot_poll,omitempty"`
	ChatID      string `json:"chat_id,omitempty"`
	ThreadID    int    `json:"thread_id,omitempty"`
	BotID       string `json:"bot_id,omitempty"`
	BotUsername string `json:"bot_username,omitempty"`
	HasToken    bool   `json:"has_token,omitempty"`
	Enabled     bool   `json:"enabled"`
	Host        string `json:"host,omitempty"`
	Port        string `json:"port,omitempty"`
	Email       string `json:"email,omitempty"`
	Address     string `json:"address,omitempty"`
	User        string `json:"user,omitempty"`
	Domain      string `json:"domain,omitempty"`
	Share       string `json:"share,omitempty"`
	HasPassword bool   `json:"has_password"`
}

type version struct {
	Settings

	Ciphertext string `json:"ciphertext,omitempty"`
}

func (in Input) settings(channel string) (Settings, error) {
	if in.Enabled == nil || in.Token != "" || in.APIProxy != "" ||
		in.Proxy != "" ||
		in.BotPoll != "" ||
		in.ChatID != "" ||
		in.ThreadID != 0 ||
		in.BotID != "" {
		return Settings{}, ErrInvalid
	}

	cfg := Settings{
		Enabled:     *in.Enabled,
		Host:        in.Host,
		Port:        in.Port,
		Email:       in.Email,
		Address:     in.Address,
		User:        in.User,
		Domain:      in.Domain,
		Share:       in.Share,
		HasPassword: *in.Enabled,
	}
	if !cfg.Enabled {
		if cfg != (Settings{}) || in.Password != "" {
			return Settings{}, ErrInvalid
		}

		return cfg, nil
	}

	if strings.ContainsAny(
		in.Host+in.Port+in.Email+in.Address+in.User+in.Domain+in.Share+in.Password,
		"\x00\r\n",
	) {
		return Settings{}, ErrInvalid
	}

	if channel == channelSMTP {
		addr, err := mail.ParseAddress(cfg.Email)
		if err != nil || addr.Address != cfg.Email ||
			!validEndpoint(cfg.Host, cfg.Port) ||
			cfg.Address != "" ||
			cfg.User != "" ||
			cfg.Domain != "" ||
			cfg.Share != "" {
			return Settings{}, ErrInvalid
		}
	} else {
		host, port, err := net.SplitHostPort(cfg.Address)
		if err != nil || !validEndpoint(host, port) ||
			strings.TrimSpace(cfg.User) == "" ||
			strings.TrimSpace(cfg.Share) == "" ||
			strings.ContainsAny(cfg.Share, `/\`) ||
			cfg.Host != "" ||
			cfg.Port != "" ||
			cfg.Email != "" {
			return Settings{}, ErrInvalid
		}
	}

	return cfg, nil
}

func validEndpoint(host, port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)

	return err == nil && n != 0 && host != "" &&
		!strings.ContainsAny(host, ` /\@[]`) &&
		(!strings.Contains(host, ":") || net.ParseIP(host) != nil)
}

func (cfg Settings) smtpConfig(pass secret.String) smtp.Config {
	return smtp.Config{
		Host:     cfg.Host,
		Port:     cfg.Port,
		Email:    cfg.Email,
		Password: pass,
	}
}

func (cfg Settings) smbConfig(pass secret.String) smb.Config {
	return smb.Config{
		Address:  cfg.Address,
		User:     cfg.User,
		Domain:   cfg.Domain,
		Share:    cfg.Share,
		Password: pass,
		Active:   cfg.Enabled,
	}
}

func probe(ctx context.Context, cfg Settings, pass secret.String) error {
	if cfg.Host != "" {
		return smtp.Check(ctx, cfg.smtpConfig(pass))
	}

	return smb.Check(ctx, cfg.smbConfig(pass))
}

// Включаем все открытые поля в AAD, чтобы подмена назначения лишала пароль силы.
func (cfg Settings) destination() string {
	if cfg.HasToken {
		return strings.Join(
			[]string{
				cfg.APIProxy,
				cfg.Proxy,
				cfg.BotPoll,
				cfg.ChatID,
				strconv.Itoa(cfg.ThreadID),
				cfg.BotID,
			},
			"\x00",
		)
	}

	return strings.Join([]string{
		cfg.Host,
		cfg.Port,
		cfg.Email,
		cfg.Address,
		cfg.User,
		cfg.Domain,
		cfg.Share,
	}, "\x00")
}

func (s *Service) encrypt(
	channel string,
	cfg Settings,
	pass string,
) (version, error) {
	v := version{Settings: cfg}

	if s.cipher == nil {
		return version{}, ErrKey
	}

	encrypted, err := s.cipher.Encrypt(
		"integration:"+channel,
		cfg.destination(),
		pass,
	)
	if err != nil {
		return version{}, ErrKey
	}

	v.Ciphertext = encrypted

	return v, nil
}

func (s *Service) decrypt(channel string, v version) (secret.String, error) {
	if s.cipher == nil {
		return "", ErrKey
	}

	pass, err := s.cipher.Decrypt(
		"integration:"+channel,
		v.destination(),
		v.Ciphertext,
	)
	if err != nil {
		return "", ErrKey
	}

	return secret.String(pass), nil
}
