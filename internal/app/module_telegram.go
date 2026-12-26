package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"prism/internal/auth"
	"prism/internal/config"
	"prism/internal/delivery/telegram"
	maxbot "prism/internal/max_bot"
	"prism/internal/models"
	"prism/internal/postgres"
	reportsvc "prism/internal/service"
	"prism/internal/shareddelivery"
	reportstore "prism/internal/store"
	tgbot "prism/internal/tg_bot"
	"prism/internal/tg_bot/handlers"
	"prism/internal/tg_bot/middlewares"
	"prism/internal/tg_bot/service"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
	"go.uber.org/fx"
)

// telegramModule регистрирует зависимости этого компонента в контейнере приложения.
var telegramModule = fx.Module(
	"telegram",
	fx.Provide(
		newTelegramBot,
		newMaxBot,
		newNotify,
		newDeliveryService,
		newReportService,
		handlers.NewAdminHandler,
		handlers.NewUserHandler,
		newMw,
		newRouter,
	),
)

// newTelegramBot создаёт Telegram-бота и возвращает его имя для привязки учёток.
func newTelegramBot(
	ctx context.Context,
	cfg *config.Config,
	log *slog.Logger,
) (*telego.Bot, tgbot.Username, error) {
	return tgbot.NewTelegramBot(ctx, cfg.TgBot, log)
}

// newMaxBot создаёт клиента Max, если интеграция включена.
func newMaxBot(
	ctx context.Context,
	cfg *config.Config,
	log *slog.Logger,
) (*maxcli.Api, error) {
	if !cfg.MaxBot.Enabled {
		return nil, nil //nolint:nilnil // Отключённый MAX не должен обращаться к API.
	}

	return maxbot.New(ctx, cfg.MaxBot, log)
}

// newNotify создаёт сервис уведомлений пользователей.
func newNotify(
	tg *telegram.ChatAdaptor,
	sessions *auth.Sessions,
	log *slog.Logger,
) *service.Notify {
	return service.NewNotify(tg, sessions, log)
}

// newDeliveryService создаёт сервис настроек доставки бота поверх хранилища ЛК.
func newDeliveryService(
	rdb *postgres.DB,
	sessions *auth.Sessions,
) *service.Delivery {
	return service.NewDelivery(
		shareddelivery.NewStore(rdb.GetConn()),
		sessions.TelegramPrincipal,
	)
}

// newReportService создаёт Telegram-сервис управления отчётами.
func newReportService(
	admission *reportsvc.RunAdmission,
	reportStore *reportstore.ReportStore,
	runStore *reportstore.RunStore,
	log *slog.Logger,
	location *time.Location,
) *service.Report {
	return service.NewReportService(
		admission,
		reportStore,
		runStore,
		log,
		location,
	)
}

// newMw создаёт middleware проверки пользователя Telegram.
func newMw(sessions *auth.Sessions) *middlewares.Mw {
	return middlewares.NewMw(sessions.TelegramPrincipal)
}

// newRouter собирает маршруты Telegram-бота и регистрирует его запуск и остановку.
func newRouter(
	appCtx context.Context,
	tg *telego.Bot,
	maxBot *maxcli.Api,
	rdb *postgres.DB,
	log *slog.Logger,
	adminHandler *handlers.AdminHandler,
	userHandler *handlers.UserHandler,
	mw *middlewares.Mw,
	sessions *auth.Sessions,
	lc fx.Lifecycle,
) (*tgbot.Router, error) {
	commands := make(chan telego.Update, 100)

	tHandler, err := th.NewBotHandler(tg, commands)
	if err != nil {
		return nil, err
	}

	store := shareddelivery.NewStore(rdb.GetConn())
	linkLimiter := auth.NewTelegramLinkLimiter()
	router := tgbot.NewRouter(
		tHandler,
		adminHandler,
		userHandler,
		mw,
		sessions,
		linkLimiter,
		store.RegisterTopic,
	)

	telegramChats := chatDiscovery{
		channel: models.ChatTypeTg,
		store:   store,
		log:     log,
		source: &tgbot.Updates{
			Bot:        tg,
			Commands:   commands,
			ApplyTopic: store.ApplyTopic,
		},
	}
	maxChats := chatDiscovery{
		channel: models.ChatTypeMax,
		store:   store,
		log:     log,
	}

	if maxBot != nil {
		maxChats.source = &maxbot.Updates{Bot: maxBot}
	}

	var workers sync.WaitGroup

	ctx, cancel := context.WithCancel(appCtx)
	lc.Append(fx.Hook{
		OnStart: func(startCtx context.Context) error {
			for _, discovery := range []chatDiscovery{telegramChats, maxChats} {
				if err := discovery.start(startCtx, ctx, &workers); err != nil {
					cancel()
					workers.Wait()

					return err
				}
			}

			go linkLimiter.Run(ctx)

			router.Start()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			cancel()
			workers.Wait()

			return router.Stop(ctx)
		},
	})

	return router, nil
}
