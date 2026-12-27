package integration

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/pkg/secret"

	"github.com/jackc/pgx/v5"
)

// Startup загружает оба канала до запуска доставки. Ошибка канала оставляет его
// выключенным. При ошибке транзакции вызывающий закрывает созданный клиент SMB.
func (s *Service) Startup(
	ctx context.Context,
	mail smtp.Config,
	share smb.Config,
	openSMB func(smb.Config) error,
) (smtp.Config, error) {
	var active smtp.Config

	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Два первых запуска не должны одновременно импортировать разные файлы.
		if _, err := tx.Exec(
			ctx,
			"lock table integration_settings in share row exclusive mode",
		); err != nil {
			return err
		}

		if err := s.importLegacy(ctx, tx, mail, share); err != nil {
			return err
		}

		for _, channel := range []string{channelSMTP, channelSMB} {
			r, err := load(ctx, tx, channel)
			if err != nil {
				return err
			}

			mailConfig, code := s.activate(ctx, channel, r.latest(), openSMB)
			if channel == channelSMTP {
				active = mailConfig
			}

			if code == r.code && (code != "" || r.pending == nil) {
				continue
			}

			if _, err = tx.Exec(ctx, `update integration_settings set
				active=case when $2='' then coalesce(pending,active) else active end,
				pending=case when $2='' then null else pending end,
				revision=revision+1, error_code=$2 where channel=$1`, channel, code); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return smtp.Config{}, err
	}

	return active, nil
}

func (s *Service) importLegacy(
	ctx context.Context,
	tx pgx.Tx,
	mail smtp.Config,
	share smb.Config,
) error {
	var count int

	if err := tx.QueryRow(ctx, "select count(*) from integration_settings").
		Scan(&count); err != nil {
		return err
	}

	if count == 2 {
		return nil
	}

	if count != 0 {
		return errors.New("incomplete integration settings")
	}

	legacy := map[string]Input{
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
	for _, channel := range []string{channelSMTP, channelSMB} {
		in := legacy[channel]

		var v version

		if *in.Enabled {
			cfg, err := in.settings(channel)
			if err != nil || in.Password == "" {
				return fmt.Errorf("import %s: %w", channel, ErrInvalid)
			}

			v, err = s.encrypt(channel, cfg, in.Password)
			if err != nil {
				return fmt.Errorf("import %s: %w", channel, err)
			}
		}

		if _, err := tx.Exec(
			ctx,
			"insert into integration_settings(channel,active) values($1,$2)",
			channel,
			v,
		); err != nil {
			return err
		}
	}

	return nil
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
		return smtp.Config{}, "key_unavailable"
	}

	secret.Register(pass)

	if channel == channelSMTP {
		if s.probe(ctx, v.Settings, pass) != nil {
			return smtp.Config{}, "check_failed"
		}

		return v.smtpConfig(pass), ""
	}

	if openSMB(v.smbConfig(pass)) != nil {
		return smtp.Config{}, "check_failed"
	}

	return smtp.Config{}, ""
}
