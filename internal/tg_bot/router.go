package tgbot

import (
	"context"
	"log/slog"

	"support_bot/internal/auth"
	"support_bot/internal/tg_bot/handlers"
	"support_bot/internal/tg_bot/middlewares"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
)

// Whitelists of metric label values: keep label cardinality bounded.
// Longer entries go before their prefixes (updateLabels takes the first match).
var (
	// botCommands перечисляет известные команды для меток метрик без высокой кардинальности.
	botCommands = []string{"start", "help", "admin", "add", "link"}
	// botCallbacks перечисляет известные callback-значения для меток метрик без высокой кардинальности.
	botCallbacks = []string{
		"reports_show_list",
		"user_report_page",
		"ignore",
		"report_gen",
		"user_back",
		"admin_reports_show_list",
		"admin_report_select",
		"admin_report_page",
		"report_resend",
		"report_get",
		"report_runs",
		"back_to_report_list",
		"manage_users",
		"list_user",
		"add_user",
		"delete_user",
		"remove_user",
		"show_user",
		"manage_chats",
		"confirm_delete_chat",
		"delete_chat",
		"show_chat",
		"manage_cron",
		"list_cron",
		"start_cron",
		"stop_cron",
		"back",
	}
)

// Router связывает команды и callback-запросы Telegram с обработчиками.
type Router struct {
	// bot отправляет сообщения через Telegram Bot API.
	bot *telego.Bot
	// handler маршрутизирует входящие обновления Telegram.
	handler *th.BotHandler
}

// NewRouter регистрирует маршруты пользователя и администратора с фильтрами доступа.
func NewRouter(
	bot *telego.Bot,
	tHandler *th.BotHandler,
	adminH *handlers.AdminHandler,
	userH *handlers.UserHandler,
	_ *handlers.TextHandler,
	mw *middlewares.Mw,
	sessions *auth.Sessions,
	linkLimiter *auth.TelegramLinkLimiter,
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

	user := base.Group(mw.UserFilter)
	user.HandleMessage(userH.Start, th.CommandEqual("start"))
	user.HandleMessage(userH.Help, th.CommandEqual("help"))
	user.HandleCallbackQuery(
		userH.LoadReports,
		th.CallbackDataEqual("reports_show_list"),
	)
	user.HandleCallbackQuery(
		userH.LoadReportsPage,
		th.CallbackDataContains("user_report_page"),
	)
	user.HandleCallbackQuery(
		userH.IgnoreReportPage,
		th.CallbackDataContains("ignore"),
	)
	user.HandleCallbackQuery(
		userH.GenerateSelectedReport,
		th.CallbackDataContains("report_gen"),
	)
	// Generic back handler to allow returning to previous user menu
	user.HandleCallbackQuery(userH.Back, th.CallbackDataEqual("user_back"))

	admin := base.Group(mw.AdminFilter)

	admin.HandleMessage(adminH.Start, th.CommandEqual("admin"))
	admin.HandleCallbackQuery(
		adminH.IgnoreReportPage,
		th.CallbackDataContains("ignore"),
	)
	admin.HandleCallbackQuery(
		adminH.ListReports,
		th.CallbackDataEqual("admin_reports_show_list"),
	)
	admin.HandleCallbackQuery(
		adminH.SelectReport,
		th.CallbackDataContains("admin_report_select"),
	)
	admin.HandleCallbackQuery(
		adminH.LoadReportPage,
		th.CallbackDataContains("admin_report_page"),
	)
	admin.HandleCallbackQuery(
		adminH.ResendSelectReport,
		th.CallbackDataContains("report_resend"),
	)
	admin.HandleCallbackQuery(
		adminH.GenerateSelectedReport,
		th.CallbackDataContains("report_get"),
	)
	admin.HandleCallbackQuery(
		adminH.ListRuns,
		th.CallbackDataContains("report_runs"),
	)
	admin.HandleCallbackQuery(
		adminH.LoadReportPage,
		th.CallbackDataContains("back_to_report_list"),
	)
	admin.HandleCallbackQuery(
		adminH.ManageUsers,
		th.CallbackDataEqual("manage_users"),
	)
	admin.HandleCallbackQuery(
		adminH.ListUsers,
		th.CallbackDataEqual("list_user"),
	)
	admin.HandleCallbackQuery(adminH.AddUser, th.CallbackDataEqual("add_user"))
	admin.HandleCallbackQuery(
		adminH.DeleteUser,
		th.CallbackDataContains("delete_user"),
	)
	admin.HandleCallbackQuery(
		adminH.RemoveUser,
		th.CallbackDataEqual("remove_user"),
	)
	admin.HandleCallbackQuery(
		adminH.ShowUser,
		th.CallbackDataContains("show_user"),
	)
	admin.HandleCallbackQuery(
		adminH.ListChats,
		th.CallbackDataEqual("manage_chats"),
	)
	admin.HandleMessage(adminH.AddChat, th.CommandEqual("add"))
	admin.HandleCallbackQuery(
		adminH.DeleteChat,
		th.CallbackDataContains("delete_chat"),
	)
	admin.HandleCallbackQuery(
		adminH.ConfirmDeleteChat,
		th.CallbackDataContains("confirm_delete_chat"),
	)
	admin.HandleCallbackQuery(
		adminH.ShowChat,
		th.CallbackDataContains("show_chat"),
	)
	admin.HandleCallbackQuery(
		adminH.ManageCrons,
		th.CallbackDataEqual("manage_cron"),
	)
	admin.HandleCallbackQuery(
		adminH.ListCrons,
		th.CallbackDataEqual("list_cron"),
	)
	admin.HandleCallbackQuery(
		adminH.StartJobs,
		th.CallbackDataEqual("start_cron"),
	)
	admin.HandleCallbackQuery(
		adminH.StopJobs,
		th.CallbackDataEqual("stop_cron"),
	)
	// Generic back handler to return to admin main menu from any submenu
	admin.HandleCallbackQuery(adminH.Back, th.CallbackDataEqual("back"))

	r := &Router{
		bot:     bot,
		handler: tHandler,
	}

	return r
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
