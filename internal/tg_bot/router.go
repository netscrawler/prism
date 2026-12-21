package tgbot

import (
	"context"
	"log/slog"

	"prism/internal/auth"
	"prism/internal/tg_bot/handlers"
	"prism/internal/tg_bot/middlewares"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
)

// Whitelists of metric label values: keep label cardinality bounded.
// Longer entries go before their prefixes (updateLabels takes the first match).
var (
	// botCommands перечисляет известные команды для меток метрик без высокой кардинальности.
	botCommands = []string{"start", "help", "admin", "link", "topic"}
	// botCallbacks перечисляет известные callback-значения для меток метрик без высокой кардинальности.
	botCallbacks = []string{
		handlers.UserReports,
		"user_report_page",
		"ignore",
		"user_back",
		handlers.AdminReports,
		"admin_report_page",
		"back_to_report_list",
		"manage_users",
		"list_user",
		"add_user",
		"delete_user",
		"remove_user",
		"show_user",
		handlers.ManageChats,
		"confirm_delete_chat_by_id",
		"chat_del",
		"confirm_delete_chat",
		"delete_chat_by_id",
		"delete_chat",
		"show_chat_by_id",
		"show_chat",
		handlers.ManageCron,
		"list_cron",
		"cron_set",
		"start_cron",
		"stop_cron",
		handlers.AdminBack,
	}
)

// Router связывает команды и callback-запросы Telegram с обработчиками.
type Router struct {
	// handler маршрутизирует входящие обновления Telegram.
	handler *th.BotHandler
}

// NewRouter регистрирует маршруты пользователя и администратора с фильтрами доступа.
func NewRouter(
	tHandler *th.BotHandler,
	adminH *handlers.AdminHandler,
	userH *handlers.UserHandler,
	mw *middlewares.Mw,
	sessions *auth.Sessions,
	linkLimiter *auth.TelegramLinkLimiter,
	topics applyTopic,
) *Router {
	base := tHandler.BaseGroup()
	base.Use(th.PanicRecovery(), metricsMiddleware)
	base.HandleMessage(func(ctx *th.Context, msg telego.Message) error {
		_, err := ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: msg.Chat.ID},
			Text: telegramLinkReply(
				ctx,
				msg,
				linkLimiter,
				sessions.ApplyTelegramLinkCode,
			),
		})

		return err
	}, th.CommandEqual("link"))

	base.Handle(mw.Authenticate, th.Or(th.AnyCommand(), th.AnyCallbackQuery()))

	base.HandleMessage(
		topics.register,
		th.CommandEqual("topic"),
		middlewares.DeliveryFilter,
	)

	private := base.Group(middlewares.PrivateChatFilter)
	user := private.Group(middlewares.ViewerFilter)
	user.HandleMessage(userH.Start, th.CommandEqual("start"))
	user.HandleMessage(userH.Help, th.CommandEqual("help"))
	user.HandleCallbackQuery(
		userH.LoadReports,
		th.CallbackDataEqual(handlers.UserReports),
	)
	user.HandleCallbackQuery(
		userH.LoadReportsPage,
		th.CallbackDataPrefix("user_report_page;"),
	)
	user.HandleCallbackQuery(
		userH.IgnoreReportPage,
		th.CallbackDataEqual("ignore"),
	)
	user.HandleCallbackQuery(
		userH.GenerateSelectedReport,
		th.CallbackDataPrefix(handlers.ReportGenerate+";"),
	)
	// Generic back handler to allow returning to previous user menu
	user.HandleCallbackQuery(userH.Back, th.CallbackDataEqual("user_back"))

	admin := private.Group(middlewares.EditorFilter)

	admin.HandleMessage(adminH.Start, th.CommandEqual("admin"))
	admin.HandleCallbackQuery(
		adminH.ListReports,
		th.CallbackDataEqual(handlers.AdminReports),
	)
	admin.HandleCallbackQuery(
		adminH.SelectReport,
		th.CallbackDataPrefix(handlers.ReportSelect+";"),
	)
	admin.HandleCallbackQuery(
		adminH.LoadReportPage,
		th.CallbackDataPrefix("admin_report_page;"),
	)
	admin.HandleCallbackQuery(
		adminH.ResendSelectReport,
		th.CallbackDataPrefix(handlers.ReportManual+";"),
	)
	admin.HandleCallbackQuery(
		adminH.GenerateSelectedReport,
		th.CallbackDataPrefix(handlers.ReportGet+";"),
	)
	admin.HandleCallbackQuery(
		adminH.ListRuns,
		th.CallbackDataPrefix(handlers.ReportJournal+";"),
	)
	admin.HandleCallbackQuery(
		adminH.LoadReportPage,
		th.CallbackDataPrefix("back_to_report_list;"),
	)

	delivery := private.Group(middlewares.DeliveryFilter)
	delivery.HandleCallbackQuery(
		adminH.ListChats,
		th.CallbackDataEqual(handlers.ManageChats),
	)
	delivery.HandleCallbackQuery(
		adminH.DeleteChat,
		th.CallbackDataPrefix("delete_chat_by_id;"),
	)
	delivery.HandleCallbackQuery(
		adminH.ConfirmDeleteChat,
		th.CallbackDataPrefix("chat_del;"),
	)
	delivery.HandleCallbackQuery(
		adminH.ShowChat,
		th.CallbackDataPrefix("show_chat_by_id;"),
	)
	delivery.HandleCallbackQuery(adminH.ListCrons, th.Or(
		th.CallbackDataEqual(handlers.ManageCron),
		th.CallbackDataEqual("list_cron"),
		th.CallbackDataPrefix("list_cron;"),
	))
	delivery.HandleCallbackQuery(
		adminH.ToggleCron,
		th.CallbackDataPrefix("cron_set;"),
	)
	delivery.HandleCallbackQuery(adminH.RefreshDeliveryMenu, th.Or(
		th.CallbackDataEqual("start_cron"), th.CallbackDataEqual("stop_cron"),
		th.CallbackDataPrefix("confirm_delete_chat_by_id;"),
	))
	// Generic back handler to return to admin main menu from any submenu
	admin.HandleCallbackQuery(
		adminH.Back,
		th.CallbackDataEqual(handlers.AdminBack),
	)

	base.HandleCallbackQuery(usersManagedOnWeb, middlewares.ViewerFilter, th.Or(
		th.CallbackDataEqual("manage_users"),
		th.CallbackDataEqual("list_user"),
		th.CallbackDataEqual("add_user"),
		th.CallbackDataEqual("remove_user"),
		th.CallbackDataPrefix("delete_user;"),
		th.CallbackDataPrefix("show_user;"),
	))
	base.HandleCallbackQuery(middlewares.DenyCallback)
	base.HandleMessage(func(ctx *th.Context, msg telego.Message) error {
		return middlewares.Reply(
			ctx,
			msg,
			"Откройте личный чат с ботом и повторите команду.",
		)
	}, th.CommandEqual("start"))
	base.HandleMessage(func(ctx *th.Context, msg telego.Message) error {
		return middlewares.Reply(
			ctx,
			msg,
			"Команда недоступна. Проверьте права в личном кабинете.",
		)
	}, th.CommandEqual("admin"), middlewares.PrivateChatFilter)

	return &Router{handler: tHandler}
}

func usersManagedOnWeb(ctx *th.Context, query telego.CallbackQuery) error {
	return ctx.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
		Text:            "Пользователями управляют в личном кабинете.",
		ShowAlert:       true,
	})
}

// Start запускает обработку обновлений Telegram в отдельной горутине, если она ещё не работает.
func (r *Router) Start() {
	if r.handler.IsRunning() {
		return
	}

	go func() {
		slog.Debug("start routing")

		err := r.handler.Start()
		slog.Debug("stop routing", slog.Any("err", err))
	}()
}

// Stop останавливает обработку обновлений Telegram с учётом контекста.
func (r *Router) Stop(ctx context.Context) error {
	return r.handler.StopWithContext(ctx)
}
