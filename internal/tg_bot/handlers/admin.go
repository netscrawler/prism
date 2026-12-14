// Package handlers обрабатывает команды Telegram-бота.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/models"
	"support_bot/internal/tg_bot/menu"
	"support_bot/internal/tg_bot/middlewares"
	"support_bot/internal/tg_bot/service"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
	tu "github.com/mymmrac/telego/telegoutil"
)

// AdminHandler обрабатывает административные команды и callback-запросы Telegram.
type AdminHandler struct {
	// bot отправляет сообщения через Telegram Bot API.
	bot *telego.Bot
	// chatService предоставляет операции с чатами.
	chatService *service.Chat
	// report предоставляет операции с отчётами.
	report *service.Report
}

// NewAdminHandler создаёт обработчик административных команд с нужными сервисами.
func NewAdminHandler(
	bot *telego.Bot,
	chatService *service.Chat,
	report *service.Report,
) *AdminHandler {
	return &AdminHandler{
		bot:         bot,
		chatService: chatService,
		report:      report,
	}
}

// Start показывает начальное меню для текущей роли пользователя.
func (h *AdminHandler) Start(ctx *th.Context, message telego.Message) error {
	return showAdminMenu(ctx, message)
}

// ListReports показывает первую страницу доступных отчётов.
func (h *AdminHandler) ListReports(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	if err := h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	}); err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rpl, err := h.report.LoadReportsWithPagination(tctx)
	if err != nil {
		return editOrSend(
			ctx,
			query,
			"Ошибка получения отчетов",
			menu.BackMarkup,
		)
	}

	mark := mapReportRPLToAdminMarkup(rpl)

	err = editOrSend(ctx, query, menu.MsgHelloReport, &mark)

	return err
}

// LoadReportPage показывает выбранную страницу списка отчётов.
func (h *AdminHandler) LoadReportPage(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	data := strings.Split(query.Data, ";")
	if len(data) != 2 {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoPage,
		})
	}

	page, err := strconv.Atoi(data[1])
	if err != nil {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoPage,
		})
	}

	err = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})
	if err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rpl, err := h.report.LoadReportByPage(tctx, page)
	if err != nil {
		_, err = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: query.Message.GetChat().ID},
			MessageID:   query.Message.GetMessageID(),
			Text:        "Ошибка получения отчетов: " + err.Error(),
			ReplyMarkup: menu.BackMarkup,
		})

		return err
	}

	mark := mapReportRPLToAdminMarkup(rpl)

	err = editOrSend(ctx, query, menu.MsgHelloReport, &mark)

	return err
}

// SelectReport показывает сведения и действия для выбранного отчёта.
func (h *AdminHandler) SelectReport(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	repInf, err := getReportInfoFromQuery(query)
	if err != nil {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoReport + err.Error(),
		})
	}

	err = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})
	if err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rpInf, err := h.report.GetReportInfoByName(tctx, repInf.ReportName)
	if err != nil {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            "Не удалось получить информацию об отчете",
		})
	}

	rpInf.ID = repInf.ID

	mark := getMarkupForReport(rpInf, repInf.PageFrom)

	return editOrSendRich(ctx, query, rpInf.String(), &mark)
}

// ListRuns показывает последние запуски выбранного отчёта.
func (h *AdminHandler) ListRuns(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	repInf, err := getReportInfoFromQuery(query)
	if err != nil {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoReport,
		})
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	runs, err := h.report.ListRuns(tctx, repInf.ReportName, 10)

	mark := telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{{{
			Text: msgBack,
			CallbackData: fmt.Sprintf(
				"admin_report_select;%s;%s;%d",
				repInf.ID,
				repInf.ReportName,
				repInf.PageFrom,
			),
		}}},
	}

	message, document := formatRuns(repInf.ReportName, runs, err)
	if document != "" {
		_, err := ctx.Bot().SendDocument(ctx, tu.Document(
			tu.ID(query.Message.GetChat().ID),
			tu.FileFromReader(strings.NewReader(document), "run-journal.txt"),
		))
		if err != nil {
			message += "\n\nНе удалось приложить файл журнала."

			return errors.Join(err, editOrSend(ctx, query, message, &mark))
		}

		message += "\n\nПолный журнал приложен файлом."
	}

	return editOrSend(ctx, query, message, &mark)
}

// ResendSelectReport ставит повторную отправку выбранного отчёта в очередь.
func (h *AdminHandler) ResendSelectReport(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	repInf, err := getReportInfoFromQuery(query)
	if err != nil {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoReport,
		})
	}

	err = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})
	if err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		15*time.Second,
	)
	defer cancel()

	if launchErr := h.report.GenerateAndSendReportByName(
		tctx,
		repInf.ReportName,
	); launchErr != nil {
		return editOrSend(
			ctx,
			query,
			reportLaunchError(launchErr, "Не удалось запустить отчёт."),
			menu.BackMarkup,
		)
	}

	return editOrSend(
		ctx,
		query,
		"Отчёт поставлен в очередь. Результат будет отправлен получателям в ближайшее время.",
		menu.BackMarkup,
	)
}

// GenerateSelectedReport запускает выбранный отчёт с указанным периодом.
func (h *AdminHandler) GenerateSelectedReport(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	repInf, err := getReportInfoFromQuery(query)
	if err != nil {
		return h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoReport,
		})
	}

	err = h.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})
	if err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		15*time.Second,
	)
	defer cancel()

	uses, err := h.report.UsesPeriod(tctx, repInf.ReportName)
	if err != nil {
		return editOrSend(
			ctx,
			query,
			reportLaunchError(err, "Не удалось получить информацию об отчете"),
			menu.BackMarkup,
		)
	}

	period, mark := periodStep(repInf, uses, fmt.Sprintf(
		"admin_report_select;%s;%s;%d",
		repInf.ID,
		repInf.ReportName,
		repInf.PageFrom,
	))
	if mark != nil {
		return editOrSend(ctx, query, "Выберите период отчёта.", mark)
	}

	title := query.Message.Message().Chat.FirstName

	chat := &models.Chat{
		ChatID:   query.Message.GetChat().ID,
		Title:    &title,
		Type:     query.Message.GetChat().Type,
		IsActive: true,
		ChType:   models.ChatTypeTg,
	}

	if err := h.report.GenerateTestReportByName(
		tctx,
		repInf.ReportName,
		chat,
		period,
	); err != nil {
		_, err = h.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:      telego.ChatID{ID: query.Message.GetChat().ID},
			MessageID:   query.Message.Message().MessageID,
			Text:        reportLaunchError(err, "Не удалось запустить отчет"),
			ReplyMarkup: menu.BackMarkup,
		})

		return err
	}

	return editOrSend(
		ctx,
		query,
		"Отчёт"+periodPhrase(period)+" поставлен в очередь."+
			" Результат придёт в этот чат в течение нескольких минут."+
			" Это пробный запуск: условие отправки не проверяется.",
		menu.BackMarkup,
	)
}

// AddChat переводит диалог в режим добавления чата.
func (h *AdminHandler) AddChat(ctx *th.Context, message telego.Message) error {
	if message.Chat.Type != telego.ChatTypePrivate &&
		message.Chat.Type != telego.ChatTypeGroup {
		_, err := ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
			ChatID: telego.ChatID{ID: message.Chat.ID},
			Text:   "Добавление чата возможно только группе.",
		})

		return err
	}

	dto := models.NewTgChatDTO(
		message.Chat.ID,
		message.Chat.Title,
		message.Chat.Type,
		message.Chat.Username,
	)
	dto.DeActivate()

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	err := h.chatService.Add(tctx, message.From.ID, dto)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		return middlewares.Reply(
			ctx,
			message,
			"Права изменились. Проверьте права в личном кабинете.",
		)
	}

	return err
}

// ListChats показывает список зарегистрированных чатов.
func (h *AdminHandler) ListChats(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	chats, err := h.chatService.GetAll(ctx.Context())
	if err != nil {
		return editOrSend(
			ctx,
			query,
			"Не удалось получить список чатов"+err.Error(),
			menu.BackMarkup,
		)
	}

	if len(chats) == 0 {
		return editOrSend(ctx, query, "Список чатов пуст", menu.BackMarkup)
	}

	rows := make([][]telego.InlineKeyboardButton, 0, len(chats)+1)
	for _, chat := range chats {
		rows = append(rows, []telego.InlineKeyboardButton{{
			Text:         fmt.Sprintf("💬 %s", chat.Title),
			CallbackData: fmt.Sprintf("show_chat_by_id;%d", chat.ID),
		}})
	}

	rows = append(rows, []telego.InlineKeyboardButton{{
		Text:         msgBackMenu,
		CallbackData: "back",
	}})

	mkp := telego.InlineKeyboardMarkup{InlineKeyboard: rows}

	return editOrSend(ctx, query, "Список чатов", &mkp)
}

// DeleteChat запрашивает подтверждение удаления выбранного чата.
func (h *AdminHandler) DeleteChat(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	chat, err := h.chatByCallback(ctx, query)
	if errors.Is(err, models.ErrNotFound) {
		return middlewares.DenyCallback(ctx, query)
	}

	if err != nil {
		return editOrSend(
			ctx,
			query,
			"Не удалось получить информацию о чате.",
			menu.BackMarkup,
		)
	}

	mark := tu.InlineKeyboard([]telego.InlineKeyboardButton{
		{
			Text:         "Да",
			CallbackData: fmt.Sprintf("confirm_delete_chat_by_id;%d", chat.ID),
		},
		{Text: "Нет", CallbackData: "back"},
	})

	return editOrSend(
		ctx,
		query,
		fmt.Sprintf(
			"Вы уверены, что хотите удалить чат %s?",
			html.EscapeString(chat.Title),
		),
		mark,
	)
}

// ConfirmDeleteChat удаляет выбранный чат после подтверждения.
func (h *AdminHandler) ConfirmDeleteChat(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	id, ok := chatCallbackID(query.Data)
	if !ok {
		return middlewares.DenyCallback(ctx, query)
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	err := h.chatService.Remove(tctx, query.From.ID, id)
	if errors.Is(err, auth.ErrInvalidCredentials) ||
		errors.Is(err, models.ErrNotFound) {
		return middlewares.DenyCallback(ctx, query)
	}

	if err != nil {
		return editOrSend(
			ctx,
			query,
			"Не удалось удалить чат.",
			menu.BackMarkup,
		)
	}

	return editOrSend(ctx, query, "Чат удалён.", menu.BackMarkup)
}

// ShowChat показывает сведения о выбранном чате.
func (h *AdminHandler) ShowChat(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	chat, err := h.chatByCallback(ctx, query)
	if errors.Is(err, models.ErrNotFound) {
		return middlewares.DenyCallback(ctx, query)
	}

	if err != nil {
		return editOrSend(
			ctx,
			query,
			"Не удалось получить информацию о чате.",
			menu.BackMarkup,
		)
	}

	text := fmt.Sprintf(
		"Чат: %s\nID: %d\nТип: %s\nАктивен: %t",
		html.EscapeString(chat.Title),
		chat.ChatID,
		html.EscapeString(chat.Type),
		chat.IsActive,
	)
	mark := tu.InlineKeyboard([]telego.InlineKeyboardButton{
		menu.Back,
		{
			Text:         "Удалить чат",
			CallbackData: fmt.Sprintf("delete_chat_by_id;%d", chat.ID),
		},
	})

	return editOrSend(ctx, query, text, mark)
}

func (h *AdminHandler) chatByCallback(
	ctx context.Context,
	query telego.CallbackQuery,
) (*models.TgChatDTO, error) {
	id, ok := chatCallbackID(query.Data)
	if !ok {
		return nil, models.ErrNotFound
	}

	return h.chatService.GetByID(ctx, id)
}

func chatCallbackID(data string) (int32, bool) {
	_, rawID, _ := strings.Cut(data, ";")
	id, err := strconv.ParseInt(rawID, 10, 32)

	if err != nil || id <= 0 {
		return 0, false
	}

	return int32(id), true
}

// ManageCrons показывает меню управления расписаниями.
func (h *AdminHandler) ManageCrons(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	mkp := telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{{
			menu.StartCron,
		}, {
			menu.StopCron,
		}, {
			menu.Back,
		}},
	}

	return editOrSend(
		ctx,
		query,
		"Управляйте автоматическими рассылками отчётов.",
		&mkp,
	)
}

// Back button: return to admin main menu.
func (h *AdminHandler) Back(ctx *th.Context, query telego.CallbackQuery) error {
	answerCallback(ctx, query)

	return editOrSend(
		ctx,
		query,
		"Панель администратора. Выберите нужное действие.",
		adminMenu(ctx),
	)
}

// ListCrons показывает список расписаний.
func (h *AdminHandler) ListCrons(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	return editOrSend(
		ctx,
		query,
		"Расписания можно запускать и останавливать через кнопки ниже",
		menu.BackMarkup,
	)
}

// StartJobs включает выполнение заданий по расписанию.
func (h *AdminHandler) StartJobs(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	if err := h.report.SetCronRunning(ctx, query.From.ID, true); err != nil {
		return middlewares.DenyCallback(ctx, query)
	}

	return editOrSend(
		ctx,
		query,
		"Рассылки запущены. Автоматические отчёты снова будут приходить по расписанию.",
		menu.BackMarkup,
	)
}

// StopJobs приостанавливает выполнение заданий по расписанию.
func (h *AdminHandler) StopJobs(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	if err := h.report.SetCronRunning(ctx, query.From.ID, false); err != nil {
		return middlewares.DenyCallback(ctx, query)
	}

	return editOrSend(
		ctx,
		query,
		"Рассылки остановлены. Автоматические отчёты временно не будут приходить.",
		menu.BackMarkup,
	)
}

// showAdminMenu отправляет главное меню с действиями по текущим правам.
func showAdminMenu(ctx *th.Context, message telego.Message) error {
	_, err := ctx.Bot().SendMessage(
		ctx,
		&telego.SendMessageParams{
			ChatID:      message.Chat.ChatID(),
			Text:        "Панель администратора. Выберите нужное действие.",
			ReplyMarkup: adminMenu(ctx),
		},
	)

	return err
}

func adminMenu(ctx context.Context) *telego.InlineKeyboardMarkup {
	p, _ := auth.PrincipalFrom(ctx)
	buttons := []telego.InlineKeyboardButton{menu.ShowReportsAdmin}

	if auth.HasPerm(p, auth.PermManageDelivery) {
		buttons = append(buttons, menu.ManageCron, menu.ManageChats)
	}

	return tu.InlineKeyboard(tu.InlineKeyboardCols(1, buttons...)...)
}
