package integration

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
)

const (
	checkFailed    = "check_failed"
	keyUnavailable = "key_unavailable"
)

var channels = []string{channelSMTP, channelSMB, channelTelegram, channelMax}

// Startup заменяет исходные настройки ботов рабочими до запуска доставки. Ошибка канала оставляет его
// выключенным. При ошибке транзакции вызывающий закрывает созданный клиент SMB.
func (s *Service) Startup(
	ctx context.Context,
	mail smtp.Config,
	share smb.Config,
	openSMB func(smb.Config) error,
	bots *Bots,
) (smtp.Config, error) {
	var (
		active  smtp.Config
		clients Bots
	)

	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Два первых запуска не должны одновременно импортировать разные файлы.
		if _, err := tx.Exec(
			ctx,
			"lock table integration_settings in share row exclusive mode",
		); err != nil {
			return err
		}

		if err := s.importLegacy(ctx, tx, mail, share, *bots); err != nil {
			return err
		}

		for _, channel := range channels {
			r, err := load(ctx, tx, channel)
			if err != nil {
				return err
			}

			v := r.latest()

			var code string

			if channel == channelTelegram || channel == channelMax {
				err = s.activateBot(ctx, tx, channel, r, &v, &clients)
				switch {
				case errors.Is(err, ErrKey):
					code = keyUnavailable
				case errors.Is(err, ErrCheck):
					code = checkFailed
				case err != nil:
					return err
				}
			} else {
				var mailConfig smtp.Config

				mailConfig, code = s.activate(ctx, channel, v, openSMB)

				if channel == channelSMTP {
					active = mailConfig
				}
			}

			if code == r.code &&
				(code != "" || r.pending == nil && r.active == v) {
				continue
			}

			if _, err = tx.Exec(ctx, `update integration_settings set
				active=case when $2='' then $3::jsonb else active end,
				pending=case when $2='' then null else pending end,
				revision=revision+1, error_code=$2 where channel=$1`, channel, code, v); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return smtp.Config{}, err
	}

	*bots = clients

	return active, nil
}

func (s *Service) importLegacy(
	ctx context.Context,
	tx pgx.Tx,
	mail smtp.Config,
	share smb.Config,
	bots Bots,
) error {
	var count, old int

	if err := tx.QueryRow(ctx, `select count(*), count(*) filter(where channel in ('smtp','smb')) from integration_settings`).
		Scan(&count, &old); err != nil {
		return err
	}

	if count == len(channels) {
		return nil
	}

	if count != old || (old != 0 && old != 2) {
		return errors.New("incomplete integration settings")
	}

	tg, mx := bots.TelegramConfig, bots.MaxConfig
	legacy := map[string]Input{
		channelTelegram: {
			Enabled:  new(tg.TelegramToken != ""),
			APIProxy: tg.APIProxy.Value(),
			Proxy:    tg.Proxy.Value(),
			Token:    tg.TelegramToken.Value(),
			BotPoll:  legacyPoll(tg.BotPoll),
			ChatID:   strconv.FormatInt(bots.Alerts.ChatID, 10),
			ThreadID: bots.Alerts.ThreadID,
		},
		channelMax: {
			Enabled:  &mx.Enabled,
			APIProxy: mx.APIProxy.Value(),
			Token:    mx.Token.Value(),
			BotPoll:  legacyPoll(mx.BotPoll),
		},
		channelSMTP: {
			Enabled:  new(mail.Host != ""),
			Host:     mail.Host,
			Port:     mail.Port,
			Email:    mail.Email,
			Password: mail.Password.Value(),
		},
		channelSMB: {
			Enabled:  &share.Active,
			Address:  share.Address,
			User:     share.User,
			Domain:   share.Domain,
			Share:    share.Share,
			Password: share.Password.Value(),
		},
	}

	for _, channel := range channels[old:] {
		v, err := s.importVersion(channel, legacy[channel])
		if err != nil {
			return fmt.Errorf("import %s: %w", channel, err)
		}

		if _, insertErr := tx.Exec(
			ctx,
			"insert into integration_settings(channel,active) values($1,$2)",
			channel,
			v,
		); insertErr != nil {
			return insertErr
		}
	}

	return nil
}

func (s *Service) importVersion(channel string, in Input) (version, error) {
	if !*in.Enabled {
		return version{}, nil
	}

	var (
		cfg Settings
		err error
	)

	credential := in.Password

	if channel == channelTelegram || channel == channelMax {
		if in.Token == "" {
			return version{}, ErrInvalid
		}

		cfg, err = in.botSettings(channel)
		credential = in.botCredentials().Value()
	} else {
		cfg, err = in.settings(channel)
	}

	if err != nil || credential == "" {
		return version{}, ErrInvalid
	}

	return s.encrypt(channel, cfg, credential)
}

func (s *Service) activate(
	ctx context.Context,
	channel string,
	v version,
	openSMB func(smb.Config) error,
) (smtp.Config, string) {
	if !v.Enabled {
		return smtp.Config{}, ""
	}

	pass, err := s.decrypt(channel, v)
	if err != nil {
		return smtp.Config{}, keyUnavailable
	}

	secret.Register(pass)

	if channel == channelSMTP {
		if s.probe(ctx, v.Settings, pass) != nil {
			return smtp.Config{}, checkFailed
		}

		return v.smtpConfig(pass), ""
	}

	if openSMB(v.smbConfig(pass)) != nil {
		return smtp.Config{}, checkFailed
	}

	return smtp.Config{}, ""
}

func legacyPoll(poll time.Duration) string {
	if poll == 0 {
		return ""
	}

	return poll.String()
}

func (s *Service) activateBot(
	ctx context.Context,
	tx pgx.Tx,
	channel string,
	r record,
	v *version,
	clients *Bots,
) error {
	if !v.Enabled {
		v.BotID = r.active.BotID

		return nil
	}

	credentials, err := s.decrypt(channel, *v)
	if err != nil {
		return err
	}

	candidate := *clients
	if candidate.open(ctx, channel, &v.Settings, credentials) != nil {
		return ErrCheck
	}

	if r.pending != nil && r.active.BotID != v.BotID {
		if resetErr := resetBot(ctx, tx, channel); resetErr != nil {
			return resetErr
		}
	}

	// При импорте ID появляется только после первой успешной проверки.
	if r.latest().BotID == "" {
		*v, err = s.encrypt(channel, v.Settings, credentials.Value())
		if err != nil {
			return err
		}
	}

	*clients = candidate

	if channel == channelTelegram {
		secret.Register(
			clients.TelegramConfig.TelegramToken,
			clients.TelegramConfig.APIProxy,
		)
		secret.RegisterDSN(clients.TelegramConfig.Proxy)
	} else {
		secret.Register(clients.MaxConfig.Token)
	}

	return nil
}
