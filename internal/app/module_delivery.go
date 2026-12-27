package app

import (
	"context"
	"errors"
	"log/slog"

	"prism/internal/config"
	"prism/internal/delivery"
	maxadp "prism/internal/delivery/max"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/delivery/telegram"
	"prism/internal/integration"
	"prism/internal/pkg/secret"
	"prism/internal/postgres"
	"prism/internal/shareddelivery"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	"github.com/mymmrac/telego"
	"go.uber.org/fx"
)

// deliveryModule регистрирует зависимости этого компонента в контейнере приложения.
var deliveryModule = fx.Module(
	"delivery",
	fx.Provide(
		newTelegramAdaptor,
		newMaxAdaptor,
		newIntegrations,
		newDeliveryClients,
		newDispatcher,
	),
)

// newTelegramAdaptor создаёт адаптер доставки в Telegram.
func newTelegramAdaptor(
	tgBot *telego.Bot,
	cfg *config.Config,
	log *slog.Logger,
) *telegram.ChatAdaptor {
	return telegram.NewChatAdaptor(tgBot, cfg.Delivery.Retry.Delays, log)
}

// newMaxAdaptor создаёт адаптер доставки в Max.
func newMaxAdaptor(
	maxBot *maxcli.Api,
	cfg *config.Config,
	log *slog.Logger,
) *maxadp.Adaptor {
	return maxadp.New(
		maxBot,
		cfg.MaxBot.APIProxy,
		cfg.MaxBot.Token,
		cfg.Delivery.Retry.Delays,
		cfg.MaxBot.Enabled,
		log,
	)
}

func newIntegrations(
	db *postgres.DB,
	cipher *secret.Cipher,
) *integration.Service {
	return integration.New(db.GetConn(), cipher)
}

// До получения блокировки исполнителя оба канала выключены.
type deliveryClients struct {
	*smtp.Sender
	*smb.SMB

	start func(context.Context) error
}

func newDeliveryClients(
	ctx context.Context,
	cfg *config.Config,
	settings *integration.Service,
	log *slog.Logger,
	lc fx.Lifecycle,
) *deliveryClients {
	clients := &deliveryClients{Sender: &smtp.Sender{}, SMB: &smb.SMB{}}
	delays := cfg.Delivery.Retry.Delays

	clients.start = func(startCtx context.Context) error {
		var share *smb.SMB

		mail, err := settings.Startup(
			startCtx,
			cfg.SMTP,
			cfg.SMB,
			func(c smb.Config) error {
				var openErr error

				share, openErr = smb.New(ctx, c, delays, log)

				return openErr
			},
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
	tg *telegram.ChatAdaptor,
	clients *deliveryClients,
	maxAdp *maxadp.Adaptor,
) *delivery.Dispatcher {
	return delivery.NewDispatcher(
		shareddelivery.NewStore(db.GetConn()).CheckChat,
		tg,
		clients,
		clients,
		maxAdp,
	)
}
