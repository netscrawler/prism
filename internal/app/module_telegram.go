package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	apihttp "prism/internal/api/http"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	maxbot "prism/internal/max_bot"
	"prism/internal/models"
	"prism/internal/postgres"
	"prism/internal/runqueue"
	reportsvc "prism/internal/service"
	"prism/internal/shareddelivery"
	reportstore "prism/internal/store"
	tgbot "prism/internal/tg_bot"
	"prism/internal/tg_bot/handlers"
	"prism/internal/tg_bot/middlewares"
	"prism/internal/tg_bot/service"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
	"go.uber.org/fx"
)

// telegramModule регистрирует зависимости этого компонента в контейнере приложения.
var telegramModule = fx.Module(
	"telegram",
	fx.Provide(
		func() *tgbot.TopicBot { return &tgbot.TopicBot{} },
		newDeliveryService,
		newReportService,
	),
)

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

// botServices связывает обработчики только с клиентами владельца очереди.
type botServices struct {
	fx.In

	Clients  *deliveryClients
	Log      *slog.Logger
	Web      apihttp.WebDeps
	Forum    *tgbot.TopicBot
	Delivery *service.Delivery
	Report   *service.Report
}

type botWorkers struct {
	discovery []chatDiscovery
	router    *tgbot.Router
	commands  chan telego.Update
	limiter   *auth.TelegramLinkLimiter
}

func (b botServices) prepare(
	ctx context.Context,
	pool *pgxpool.Pool,
) (botWorkers, error) {
	if err := b.Clients.start(ctx); err != nil {
		return botWorkers{}, err
	}

	q := sqlcgen.New(pool)
	store := shareddelivery.NewStore(pool)
	check := func(ctx context.Context) error { return runqueue.CheckLease(ctx, q) }
	tg := chatDiscovery{
		channel: models.ChatTypeTg,
		store:   store,
		log:     b.Log,
		check:   check,
	}
	mx := chatDiscovery{
		channel: models.ChatTypeMax,
		store:   store,
		log:     b.Log,
		check:   check,
	}
	bots := b.Clients.bots

	var workers botWorkers

	if bot := bots.Telegram; bot != nil {
		workers.commands = make(chan telego.Update)

		handler, err := th.NewBotHandler(bot, workers.commands)
		if err != nil {
			return workers, err
		}

		sessions := b.Web.Sessions

		workers.limiter = auth.NewTelegramLinkLimiter()
		workers.router = tgbot.NewRouter(handler,
			handlers.NewAdminHandler(bot, b.Delivery, b.Report),
			handlers.NewUserHandler(bot, b.Report),
			middlewares.NewMw(sessions.TelegramPrincipal),
			sessions, workers.limiter, store.RegisterTopic)
		tg.source = &tgbot.Updates{
			Bot:        bot,
			BotPoll:    bots.TelegramConfig.BotPoll,
			Commands:   workers.commands,
			ApplyTopic: store.ApplyTopic,
			Check:      check,
		}
		b.Forum.Bot = bot
		b.Web.Auth.WithTelegramBotUsername(bots.Username, b.Forum.Current)
	}

	if bots.Max != nil {
		mx.source = &maxbot.Updates{Bot: bots.Max}
	}

	workers.discovery = []chatDiscovery{tg, mx}
	for i := range workers.discovery {
		if err := workers.discovery[i].prepare(ctx); err != nil {
			return workers, err
		}
	}

	return workers, nil
}

// run завершается до освобождения блокировки исполнителя.
func (w botWorkers) run(ctx context.Context) {
	var workers sync.WaitGroup

	if w.router != nil {
		workers.Go(func() { w.limiter.Run(ctx) })
		w.router.Start()
	}

	for _, d := range w.discovery {
		d.start(ctx, &workers)
	}

	workers.Wait()

	if w.router != nil {
		close(w.commands)

		if err := w.router.Stop(context.WithoutCancel(ctx)); err != nil {
			slog.Warn("cannot stop telegram router")
		}
	}
}
