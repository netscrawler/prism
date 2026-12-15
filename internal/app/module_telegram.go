package app

import (
	"context"
	"log/slog"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/config"
	"support_bot/internal/delivery/telegram"
	eventcreator "support_bot/internal/event_creator"
	maxbot "support_bot/internal/max_bot"
	"support_bot/internal/postgres"
	"support_bot/internal/sheduler"
	reportstore "support_bot/internal/store"
	tgbot "support_bot/internal/tg_bot"
	"support_bot/internal/tg_bot/handlers"
	"support_bot/internal/tg_bot/middlewares"
	"support_bot/internal/tg_bot/service"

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
		newChatStore,
		newNotify,
		newChatService,
		newScheduleAPI,
		newReportService,
		newAdminHandler,
		newUserHandler,
		newMw,
		newRouter,
	),
)

// newTelegramBot создаёт Telegram-бота и обработчик его обновлений.
func newTelegramBot(
	ctx context.Context,
	cfg *config.Config,
	log *slog.Logger,
) (*telego.Bot, *th.BotHandler, error) {
	return tgbot.NewTelegramBot(ctx, cfg.TgBot, log)
}

// newMaxBot создаёт клиента Max, если интеграция включена.
func newMaxBot(
	ctx context.Context,
	cfg *config.Config,
	log *slog.Logger,
) (*maxcli.Api, error) {
	maxBot, err := maxbot.New(ctx, cfg.MaxBot, log)
	if err != nil && cfg.MaxBot.Enabled {
		return nil, err
	}

	return maxBot, nil
}

// newChatStore создаёт хранилище чатов из основного пула PostgreSQL.
func newChatStore(rdb *postgres.DB, log *slog.Logger) *reportstore.ChatStore {
	return reportstore.NewChatStore(rdb.GetConn(), log)
}

// newNotify создаёт сервис уведомлений пользователей.
func newNotify(
	tg *telegram.ChatAdaptor,
	sessions *auth.Sessions,
	log *slog.Logger,
) *service.Notify {
	return service.NewNotify(tg, sessions, log)
}

// newChatService создаёт сервис управления чатами и уведомлениями.
func newChatService(
	chatStore *reportstore.ChatStore,
	notify *service.Notify,
	sessions *auth.Sessions,
) *service.Chat {
	return service.NewChat(chatStore, notify, sessions.TelegramPrincipal)
}

// newScheduleAPI связывает канал команд с API планировщика.
func newScheduleAPI(shdAPI chan sheduler.SheduleAPIEvent) *sheduler.SheduleAPI {
	return sheduler.NewSheduleAPI(shdAPI)
}

// newReportService создаёт Telegram-сервис управления отчётами.
func newReportService(
	shed *sheduler.SheduleAPI,
	evAPI *eventcreator.EventAPI,
	reportStore *reportstore.ReportStore,
	runStore *reportstore.RunStore,
	sessions *auth.Sessions,
	log *slog.Logger,
	location *time.Location,
) *service.Report {
	return service.NewReportService(
		shed,
		evAPI,
		reportStore,
		runStore,
		sessions.TelegramPrincipal,
		log,
		location,
	)
}

// newAdminHandler создаёт обработчик команд администратора.
func newAdminHandler(
	tgBot *telego.Bot,
	chatService *service.Chat,
	reportService *service.Report,
) *handlers.AdminHandler {
	return handlers.NewAdminHandler(
		tgBot,
		chatService,
		reportService,
	)
}

// newUserHandler создаёт обработчик команд пользователя.
func newUserHandler(
	tgBot *telego.Bot,
	reportService *service.Report,
) *handlers.UserHandler {
	userHandler := handlers.NewUserHandler(tgBot, reportService)

	return &userHandler
}

// newMw создаёт middleware проверки пользователя Telegram.
func newMw(sessions *auth.Sessions) *middlewares.Mw {
	return middlewares.NewMw(sessions.TelegramPrincipal)
}

// newRouter собирает маршруты Telegram-бота и регистрирует его запуск и остановку.
func newRouter(
	appCtx context.Context,
	tHandler *th.BotHandler,
	adminHandler *handlers.AdminHandler,
	userHandler *handlers.UserHandler,
	mw *middlewares.Mw,
	sessions *auth.Sessions,
	lc fx.Lifecycle,
) *tgbot.Router {
	linkLimiter := auth.NewTelegramLinkLimiter()
	router := tgbot.NewRouter(
		tHandler,
		adminHandler,
		userHandler,
		mw,
		sessions,
		linkLimiter,
	)

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go linkLimiter.Run(appCtx)

			router.Start()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			return router.Stop(ctx)
		},
	})

	return router
}
