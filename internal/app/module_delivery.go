package app

import (
	"context"
	"errors"
	"log/slog"

	"prism/internal/auth"
	"prism/internal/config"
	"prism/internal/delivery"
	maxadp "prism/internal/delivery/max"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/delivery/telegram"
	"prism/internal/integration"
	"prism/internal/pkg/secret"
	"prism/internal/postgres"
	"prism/internal/runlog"
	"prism/internal/shareddelivery"
	"prism/internal/tg_bot/service"

	"go.uber.org/fx"
)

// deliveryModule регистрирует зависимости этого компонента в контейнере приложения.
var deliveryModule = fx.Module(
	"delivery",
	fx.Provide(
		newIntegrations,
		newDeliveryClients,
		newDispatcher,
	),
)

func newIntegrations(
	db *postgres.DB,
	cipher *secret.Cipher,
) *integration.Service {
	return integration.New(db.GetConn(), cipher)
}

// До получения блокировки исполнителя все каналы выключены.
type deliveryClients struct {
	*smtp.Sender
	*smb.SMB

	runlog.Alerter

	tg    *telegram.ChatAdaptor
	max   *maxadp.Adaptor
	bots  integration.Bots
	start func(context.Context) error
}

func newDeliveryClients(
	ctx context.Context,
	cfg *config.Config,
	settings *integration.Service,
	log *slog.Logger,
	lc fx.Lifecycle,
	sessions *auth.Sessions,
) *deliveryClients {
	delays := cfg.Delivery.Retry.Delays
	clients := &deliveryClients{
		Sender: &smtp.Sender{}, SMB: &smb.SMB{},
		tg:  telegram.NewChatAdaptor(nil, delays, log),
		max: maxadp.New(nil, "", "", delays, false, log),
	}
	notify := service.NewNotify(clients.tg, sessions, log)

	clients.start = func(startCtx context.Context) error {
		var share *smb.SMB

		bots := integration.Bots{
			TelegramConfig: cfg.TgBot,
			MaxConfig:      cfg.MaxBot,
			Alerts:         cfg.Alerts,
		}

		mail, err := settings.Startup(
			startCtx,
			cfg.SMTP,
			cfg.SMB,
			func(c smb.Config) error {
				var openErr error

				share, openErr = smb.New(ctx, c, delays, log)

				return openErr
			},
			&bots,
		)
		if err != nil {
			if share != nil {
				err = errors.Join(err, share.Close())
			}

			return err
		}

		if share != nil {
			clients.SMB = share
		}

		clients.Sender = smtp.New(mail, delays, log)
		clients.bots = bots
		*clients.tg = *telegram.NewChatAdaptor(bots.Telegram, delays, log)
		*clients.max = *maxadp.New(bots.Max, bots.MaxConfig.APIProxy.Value(), bots.MaxConfig.Token, delays, bots.Max != nil, log)
		clients.Alerter = runlog.NewTgAlerter(bots.Alerts, clients.tg, notify)

		return nil
	}
	lc.Append(
		fx.Hook{OnStop: func(context.Context) error { return clients.Close() }},
	)

	return clients
}

// newDispatcher объединяет адаптеры доставки и настройку повторных попыток.
func newDispatcher(
	db *postgres.DB,
	clients *deliveryClients,
) *delivery.Dispatcher {
	return delivery.NewDispatcher(
		shareddelivery.NewStore(db.GetConn()).CheckDelivery,
		clients.tg,
		clients,
		clients,
		clients.max,
	)
}
