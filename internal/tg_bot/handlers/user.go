package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"support_bot/internal/models"
	"support_bot/internal/tg_bot/menu"
	"support_bot/internal/tg_bot/middlewares"
	"support_bot/internal/tg_bot/service"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
	tu "github.com/mymmrac/telego/telegoutil"
)

// UserHandler обрабатывает пользовательские команды и callback-запросы Telegram.
type UserHandler struct {
	// bot отправляет сообщения через Telegram Bot API.
	bot *telego.Bot
	// report предоставляет операции с отчётами.
	report *service.Report
}

// NewUserHandler создаёт обработчик пользовательских команд с нужными сервисами.
func NewUserHandler(
	bot *telego.Bot,
	reportService *service.Report,
) UserHandler {
	return UserHandler{
		bot:    bot,
		report: reportService,
	}
}

// showUserMenu отправляет пользователю главное меню.
func showUserMenu(bot *telego.Bot, message telego.Message) error {
	rmkp := tu.InlineKeyboard(
		tu.InlineKeyboardCols(1, menu.ShowReports)...)

	_, err := bot.SendMessage(
		context.Background(),
		&telego.SendMessageParams{
			ChatID:      message.Chat.ChatID(),
			Text:        "Здравствуйте! Я помогу быстро получить нужные отчёты.\n\nНажмите кнопку ниже, чтобы выбрать отчёт и отправить его в этот чат.",
			ReplyMarkup: rmkp,
		},
	)

	return err
}

// Текст ниже содержит справку по командам пользователя.
const (
	// helpMsg содержит справочный текст команды help.
	helpMsg = `
Вот что можно сделать:
• /start — открыть главное меню
• Нажмите «📊 Выбрать отчёт» и выберите нужный вариант
• После запуска отчёт будет отправлен в этот чат
`
)

// Start показывает начальное меню для текущей роли пользователя.
func (u *UserHandler) Start(ctx *th.Context, message telego.Message) error {
	return showUserMenu(ctx.Bot(), message)
}

// Help отправляет справку по командам бота.
func (u *UserHandler) Help(ctx *th.Context, message telego.Message) error {
	_, err := ctx.Bot().SendMessage(ctx.Context(), &telego.SendMessageParams{
		ChatID: tu.ID(message.Chat.ID),
		Text:   helpMsg,
	})
	if err != nil {
		slog.ErrorContext(ctx, "send telegram help", slog.Any("error", err))

		return err
	}

	return nil
}

// Back returns user to main user menu when "back" callback is pressed.
func (u *UserHandler) Back(ctx *th.Context, query telego.CallbackQuery) error {
	answerCallback(ctx, query)

	rmkp := tu.InlineKeyboard(
		tu.InlineKeyboardCols(1, menu.ShowReports)...)

	return editOrSend(
		ctx,
		query,
		"Здравствуйте! Я помогу быстро получить нужные отчёты.\n\nНажмите кнопку ниже, чтобы выбрать отчёт и отправить его в этот чат.",
		rmkp,
	)
}

// LoadReportsPage показывает выбранную страницу пользовательского списка отчётов.
func (u *UserHandler) LoadReportsPage(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	data := strings.Split(query.Data, ";")
	if len(data) != 2 {
		return u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoPage,
		})
	}

	page, err := strconv.Atoi(data[1])
	if err != nil {
		return u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoPage,
		})
	}

	err = u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})
	if err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rpl, err := u.report.LoadReportByPage(tctx, page)
	if err != nil {
		_, err = u.bot.EditMessageText(ctx, &telego.EditMessageTextParams{
			ChatID:    telego.ChatID{ID: query.Message.GetChat().ID},
			MessageID: query.Message.GetMessageID(),
			Text:      "Ошибка получения отчетов: " + err.Error(),
		})

		return err
	}

	mark := mapReportRPLToMarkup(rpl)

	err = editOrSend(ctx, query, menu.MsgHelloReport, &mark)

	return err
}

// IgnoreReportPage подтверждает callback, который не меняет текущую страницу.
func (u *UserHandler) IgnoreReportPage(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	err := u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})

	return err
}

// GenerateSelectedReport запускает выбранный отчёт с указанным периодом.
func (u *UserHandler) GenerateSelectedReport(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	rep, err := getReportInfoFromQuery(query)
	if err != nil {
		return u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
			Text:            msgNoReport,
		})
	}

	tctx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		15*time.Second,
	)
	defer cancel()

	uses, err := u.report.UsesPeriod(tctx, rep.ReportName)
	if errors.Is(err, models.ErrNotFound) {
		return middlewares.DenyCallback(ctx, query)
	}

	if ackErr := u.bot.AnswerCallbackQuery(
		ctx,
		&telego.AnswerCallbackQueryParams{
			CallbackQueryID: query.ID,
		},
	); ackErr != nil {
		return ackErr
	}

	const retryMessage = "Не удалось запустить отчёт. Повторите попытку позже."

	if err != nil {
		return editOrSend(ctx, query, reportLaunchError(err, retryMessage), nil)
	}

	period, mark := periodStep(
		rep,
		uses,
		fmt.Sprintf("user_report_page;%d", rep.PageFrom),
	)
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

	err = u.report.GenerateReportByName(tctx, rep.ReportName, chat, period)
	if errors.Is(err, models.ErrNotFound) {
		return editOrSend(ctx, query, middlewares.StaleCallback, nil)
	}

	if err != nil {
		return editOrSend(ctx, query, reportLaunchError(err, retryMessage), nil)
	}

	return editOrSend(
		ctx,
		query,
		"Отчёт"+periodPhrase(period)+" поставлен в очередь."+
			" Результат придёт в этот чат в течение нескольких минут.",
		nil,
	)
}

// LoadReports показывает первую страницу доступных пользователю отчётов.
func (u *UserHandler) LoadReports(
	ctx *th.Context,
	query telego.CallbackQuery,
) error {
	if err := u.bot.AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	}); err != nil {
		return err
	}

	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	rpl, err := u.report.LoadReportsWithPagination(tctx)
	if err != nil {
		return editOrSend(ctx, query, "Ошибка получения отчетов", nil)
	}

	mark := mapReportRPLToMarkup(rpl)

	err = editOrSend(ctx, query, menu.MsgHelloReport, &mark)

	return err
}
