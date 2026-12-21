package app

import (
	"context"
	"log/slog"

	"prism/internal/config"
	"prism/internal/delivery"
	maxadp "prism/internal/delivery/max"
	"prism/internal/delivery/smb"
	"prism/internal/delivery/smtp"
	"prism/internal/delivery/telegram"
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
		newSMTP,
		newSMB,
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

// newSMTP создаёт почтовый адаптер доставки.
func newSMTP(cfg *config.Config, log *slog.Logger) *smtp.Sender {
	return smtp.New(cfg.SMTP, cfg.Delivery.Retry.Delays, log)
}

// newSMB создаёт адаптер доставки в сетевую шару SMB.
func newSMB(
	ctx context.Context,
	cfg *config.Config,
	log *slog.Logger,
	lc fx.Lifecycle,
) (*smb.SMB, error) {
	smbS, err := smb.New(ctx, cfg.SMB, cfg.Delivery.Retry.Delays, log)
	if err != nil {
		return nil, err
	}

	lc.Append(fx.Hook{
		OnStop: func(context.Context) error {
			return smbS.Close()
		},
	})

	return smbS, nil
}

// newDispatcher объединяет адаптеры доставки и настройку повторных попыток.
func newDispatcher(
	db *postgres.DB,
	tg *telegram.ChatAdaptor,
	smbS *smb.SMB,
	smtpS *smtp.Sender,
	maxAdp *maxadp.Adaptor,
) *delivery.Dispatcher {
	return delivery.NewDispatcher(
		shareddelivery.NewStore(db.GetConn()).CheckChat,
		tg,
		smbS,
		smtpS,
		maxAdp,
	)
}
