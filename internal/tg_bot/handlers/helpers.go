package handlers

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"
	"prism/internal/tg_bot/middlewares"
	"prism/internal/tg_bot/service"

	"github.com/google/uuid"
	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
	"github.com/mymmrac/telego/telegoutil"
)

func staleReportCallback(err error) bool {
	_, conflict := errors.AsType[*models.VersionConflictError](err)

	return conflict || errors.Is(err, models.ErrNotFound) ||
		errors.Is(
			err,
			auth.ErrPermissionDenied,
		) || errors.Is(err, auth.ErrInvalidCredentials)
}

func reportLaunchError(err error, fallback string) string {
	switch {
	case staleReportCallback(err):
		return middlewares.StaleCallback
	case errors.Is(err, service.ErrReportRequiresRequest):
		return "Отчёт запускается только из личного кабинета."
	case errors.Is(err, runqueue.ErrQueueFull):
		return "Очередь запусков заполнена. Повторите через несколько секунд."
	case errors.Is(err, store.ErrNothingToDeliver):
		return "У отчёта нет форматов, которые можно отправить в Telegram."
	case errors.Is(err, runqueue.ErrBusy),
		errors.Is(err, runqueue.ErrAuthorBusy):
		return "Отчёт уже поставлен в очередь или выполняется."
	case errors.Is(err, runqueue.ErrExecutorUnavailable):
		return "Исполнитель временно недоступен. Повторите позже."
	}

	return fallback
}

// Ограничения ниже задают размеры callback-данных и текста ошибки.
const (
	// maxCallbackData ограничивает длину callback-данных Telegram.
	maxCallbackData = 64
	// runErrMaxRunes ограничивает длину текста ошибки запуска в сообщении.
	runErrMaxRunes = 200
	// telegramMessageMax ограничивает объём текста сообщения.
	telegramMessageMax = 4096
)

// mapReportRPLToMarkup строит кнопки пользовательского списка отчётов.
func mapReportRPLToMarkup(rp models.LoadReportRPL) telego.InlineKeyboardMarkup {
	rows := make([][]telego.InlineKeyboardButton, 0, len(rp.Reports)+1)

	for _, report := range rp.Reports {
		callback := reportCallback{
			ID: report.ID, Revision: report.Revision, Page: rp.CurrentPage,
			Step: reportPeriodStep(report.UsesPeriod),
		}

		rows = append(rows, []telego.InlineKeyboardButton{
			{Text: report.Title, CallbackData: callback.data(ReportGenerate)},
		})
	}

	navRow := make([]telego.InlineKeyboardButton, 0, 3)

	if rp.CurrentPage > 1 {
		navRow = append(navRow, telego.InlineKeyboardButton{
			Text:         "⬅️",
			CallbackData: fmt.Sprintf("user_report_page;%d", rp.CurrentPage-1),
		})
	}

	navRow = append(navRow, telego.InlineKeyboardButton{
		Text:         fmt.Sprintf("%d/%d", rp.CurrentPage, rp.PageCount),
		CallbackData: "ignore",
	})

	if rp.CurrentPage < rp.PageCount {
		navRow = append(navRow, telego.InlineKeyboardButton{
			Text:         "➡️",
			CallbackData: fmt.Sprintf("user_report_page;%d", rp.CurrentPage+1),
		})
	}

	rows = append(rows, navRow)

	return telego.InlineKeyboardMarkup{
		InlineKeyboard: rows,
	}
}

// mapReportRPLToAdminMarkup строит кнопки административного списка отчётов.
func mapReportRPLToAdminMarkup(
	rp models.LoadReportRPL,
) telego.InlineKeyboardMarkup {
	rows := make([][]telego.InlineKeyboardButton, 0, len(rp.Reports)+2)

	for _, report := range rp.Reports {
		callback := reportCallback{
			ID:       report.ID,
			Revision: report.Revision,
			Page:     rp.CurrentPage,
			Step:     noPeriod,
		}

		rows = append(rows, []telego.InlineKeyboardButton{
			{Text: report.Title, CallbackData: callback.data(ReportSelect)},
		})
	}

	navRow := make([]telego.InlineKeyboardButton, 0, 3)

	if rp.CurrentPage > 1 {
		navRow = append(navRow, telego.InlineKeyboardButton{
			Text:         "⬅️",
			CallbackData: fmt.Sprintf("admin_report_page;%d", rp.CurrentPage-1),
		})
	}

	navRow = append(navRow, telego.InlineKeyboardButton{
		Text:         fmt.Sprintf("%d/%d", rp.CurrentPage, rp.PageCount),
		CallbackData: "ignore",
	})

	if rp.CurrentPage < rp.PageCount {
		navRow = append(navRow, telego.InlineKeyboardButton{
			Text:         "➡️",
			CallbackData: fmt.Sprintf("admin_report_page;%d", rp.CurrentPage+1),
		})
	}

	rows = append(rows, navRow, []telego.InlineKeyboardButton{backButton})

	return telego.InlineKeyboardMarkup{
		InlineKeyboard: rows,
	}
}

// getMarkupForReport строит кнопки действий для выбранного отчёта.
func getMarkupForReport(
	r models.ReportInfo,
	pageFrom int,
) telego.InlineKeyboardMarkup {
	callback := reportCallback{
		ID:       r.ID,
		Revision: r.Revision,
		Page:     pageFrom,
		Step:     noPeriod,
	}
	manual := callback.data(ReportManual)
	journal := callback.data(ReportJournal)

	callback.Step = reportPeriodStep(r.UsesPeriod)

	markup := telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				{
					Text: msgBack,
					CallbackData: fmt.Sprintf(
						"back_to_report_list;%d",
						pageFrom,
					),
				},
				{Text: "▶️ Запустить", CallbackData: manual},
				{Text: "📤 Получить", CallbackData: callback.data(ReportGet)},
			},
		},
	}
	if !r.Restricted {
		markup.InlineKeyboard = append(
			markup.InlineKeyboard,
			[]telego.InlineKeyboardButton{
				{Text: "🧾 Запуски", CallbackData: journal},
			},
		)
	}

	return markup
}

// answerCallback подтверждает callback-запрос Telegram.
func answerCallback(ctx *th.Context, query telego.CallbackQuery) {
	err := ctx.Bot().AnswerCallbackQuery(ctx, &telego.AnswerCallbackQueryParams{
		CallbackQueryID: query.ID,
	})
	if err != nil {
		slog.Warn("answer callback query", slog.Any("error", err))
	}
}

// editOrSend обновляет сообщение с кнопками или отправляет новое, когда обновление недоступно.
func editOrSend(
	ctx *th.Context,
	query telego.CallbackQuery,
	text string,
	markup *telego.InlineKeyboardMarkup,
) error {
	_, err := ctx.Bot().EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:          telegoutil.ID(query.Message.GetChat().ID),
		MessageID:       query.Message.GetMessageID(),
		InlineMessageID: query.InlineMessageID,
		ParseMode:       telego.ModeHTML,
		Text:            text,
		ReplyMarkup:     markup,
	})
	if err == nil {
		answerCallback(ctx, query)

		return nil
	}

	_, sendErr := ctx.Bot().SendMessage(ctx, &telego.SendMessageParams{
		ChatID:      telegoutil.ID(query.Message.GetChat().ID),
		Text:        text,
		ParseMode:   telego.ModeHTML,
		ReplyMarkup: markup,
	})
	if sendErr != nil {
		return sendErr
	}

	answerCallback(ctx, query)

	return nil
}

// editOrSendRich обновляет или отправляет сообщение с HTML-разметкой.
func editOrSendRich(
	ctx *th.Context,
	query telego.CallbackQuery,
	text string,
	markup *telego.InlineKeyboardMarkup,
) error {
	_, err := ctx.Bot().EditMessageText(ctx, &telego.EditMessageTextParams{
		ChatID:          telegoutil.ID(query.Message.GetChat().ID),
		MessageID:       query.Message.GetMessageID(),
		InlineMessageID: query.InlineMessageID,
		ReplyMarkup:     markup,
		RichMessage:     &telego.InputRichMessage{HTML: text},
	})
	if err == nil {
		answerCallback(ctx, query)

		return nil
	}

	_, sendErr := ctx.Bot().SendRichMessage(ctx, &telego.SendRichMessageParams{
		ChatID:      telegoutil.ID(query.Message.GetChat().ID),
		ReplyMarkup: markup,
		RichMessage: telego.InputRichMessage{HTML: text},
	})
	if sendErr != nil {
		return sendErr
	}

	answerCallback(ctx, query)

	return nil
}

// Префиксы отчётов в callback с UUID и ревизией.
const (
	ReportSelect   = "rs2"
	ReportJournal  = "rj2"
	ReportGenerate = "rg2"
	ReportGet      = "rt2"
	ReportManual   = "rm2"

	choosePeriod = "?"
	noPeriod     = "-"
)

type reportCallback struct {
	ID       uuid.UUID
	Revision int64
	Page     int
	Step     string
}

func (r reportCallback) data(action string) string {
	return strings.Join([]string{
		action,
		base64.RawURLEncoding.EncodeToString(r.ID[:]),
		strconv.FormatInt(r.Revision, 36),
		strconv.FormatInt(int64(r.Page), 36),
		r.Step,
	}, ";")
}

func parseReportCallback(data string) (reportCallback, error) {
	fields := strings.Split(data, ";")
	invalid := errors.New("invalid report callback")

	if len(data) > maxCallbackData || len(fields) != 5 {
		return reportCallback{}, invalid
	}

	idBytes, err := base64.RawURLEncoding.Strict().DecodeString(fields[1])
	if err != nil {
		return reportCallback{}, invalid
	}

	id, err := uuid.FromBytes(idBytes)
	if err != nil || id == uuid.Nil {
		return reportCallback{}, invalid
	}

	revision, err := strconv.ParseInt(fields[2], 36, 64)
	if err != nil || revision <= 0 {
		return reportCallback{}, invalid
	}

	page, err := strconv.ParseInt(fields[3], 36, strconv.IntSize)
	if err != nil || page <= 0 {
		return reportCallback{}, invalid
	}

	step := fields[4]
	switch fields[0] {
	case ReportGenerate, ReportGet:
		_, preset := models.PeriodByCode(step)
		if !preset && step != choosePeriod && step != noPeriod {
			return reportCallback{}, invalid
		}

	case ReportSelect, ReportManual, ReportJournal:
		if step != noPeriod {
			return reportCallback{}, invalid
		}

	default:
		return reportCallback{}, invalid
	}

	return reportCallback{
		ID:       id,
		Revision: revision,
		Page:     int(page),
		Step:     step,
	}, nil
}

func reportPeriodStep(usesPeriod bool) string {
	if usesPeriod {
		return choosePeriod
	}

	return noPeriod
}

func periodMarkup(
	rep reportCallback,
	action, back string,
) *telego.InlineKeyboardMarkup {
	button := func(text string, period models.PeriodName) telego.InlineKeyboardButton {
		rep.Step = period.Code()

		return telego.InlineKeyboardButton{
			Text:         text,
			CallbackData: rep.data(action),
		}
	}

	return &telego.InlineKeyboardMarkup{
		InlineKeyboard: [][]telego.InlineKeyboardButton{
			{
				button("Сегодня", models.PeriodToday),
				button("Вчера", models.PeriodYesterday),
			},
			{
				button("Неделя (7 дн.)", models.PeriodWeek),
				button("Прошлый месяц", models.PeriodMonth),
			},
			{{Text: msgBack, CallbackData: back}},
		},
	}
}

func launchReport(
	ctx *th.Context,
	query telego.CallbackQuery,
	reports *service.Report,
	kind models.RunKind,
) error {
	rep, err := parseReportCallback(query.Data)
	if err != nil {
		return middlewares.DenyCallback(ctx, query)
	}

	tctx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		15*time.Second,
	)
	defer cancel()

	const failureMessage = "Не удалось запустить отчёт. Повторите попытку позже."

	if rep.Step == choosePeriod {
		if err := reports.CheckPeriodChoice(
			tctx,
			rep.ID,
			rep.Revision,
			kind == models.RunKindTest,
		); err != nil {
			if staleReportCallback(err) {
				return middlewares.DenyCallback(ctx, query)
			}

			return editOrSend(
				ctx,
				query,
				reportLaunchError(err, failureMessage),
				nil,
			)
		}

		action := ReportGenerate
		back := fmt.Sprintf("user_report_page;%d", rep.Page)

		if kind == models.RunKindTest {
			action = ReportGet

			selection := rep

			selection.Step = noPeriod
			back = selection.data(ReportSelect)
		}

		return editOrSend(
			ctx,
			query,
			"Выберите период отчёта.",
			periodMarkup(rep, action, back),
		)
	}

	request := runqueue.RunRequest{
		ReportID: rep.ID, ReportRevision: rep.Revision,
		Mode: string(kind), Confirm: kind == models.RunKindManual,
	}
	period, chosen := models.PeriodByCode(rep.Step)

	if chosen {
		preset := string(period)

		request.Period = &models.PeriodRequest{Preset: &preset}
	}

	// Токен начинается с числового ID бота, не меняющегося при ротации.
	botID, _, _ := strings.Cut(ctx.Bot().Token(), ":")
	key := fmt.Sprintf("telegram:%s:%020d", botID, ctx.UpdateID())

	if err := reports.Enqueue(tctx, key, request, query.From.ID); err != nil {
		if staleReportCallback(err) {
			return middlewares.DenyCallback(ctx, query)
		}

		return editOrSend(
			ctx,
			query,
			reportLaunchError(err, failureMessage),
			nil,
		)
	}

	message := "Отчёт" + periodPhrase(period) + " поставлен в очередь."
	switch kind {
	case models.RunKindTest:
		message += " Результат придёт в этот чат. Это пробный запуск: условие отправки не проверяется."
	case models.RunKindManual:
		message += " Результат будет отправлен получателям."
	default:
		message += " Результат придёт в этот чат."
	}

	return editOrSend(ctx, query, message, nil)
}

// periodPhrase — « за вчера» для текста подтверждения; для пустого периода — "".
func periodPhrase(p models.PeriodName) string {
	switch p {
	case models.PeriodToday:
		return " за сегодня"
	case models.PeriodYesterday:
		return " за вчера"
	case models.PeriodWeek:
		return " за неделю"
	case models.PeriodMonth:
		return " за прошлый месяц"
	default:
		return ""
	}
}

// runStatusIcon сопоставляет статус запуска с символом для сообщения.
var runStatusIcon = map[models.RunStatus]string{
	models.RunStatusSuccess:     "✅",
	models.RunStatusSkipped:     "⏭",
	models.RunStatusFailed:      "❌",
	models.RunStatusPartial:     "⚠️",
	models.RunStatusInterrupted: "🛑",
	models.RunStatusCancelled:   "🚫",
}

// formatRuns форматирует историю запусков отчёта для Telegram.
func formatRuns(name string, runs []models.Run, err error) (string, string) {
	const heading = "🧾 Последние запуски "

	head := heading + "<b>" + html.EscapeString(name) + "</b>"
	switch {
	case err != nil:
		return head + "\n\nНе удалось получить журнал запусков.", ""
	case len(runs) == 0:
		return head + "\n\nЗапусков пока нет.", ""
	}

	var full strings.Builder

	for _, run := range runs {
		full.WriteString("\n\n" + runText(run))
		writeRunNodes(&full, run.Nodes)
	}

	complete := head + html.EscapeString(full.String())
	if fitsTelegramMessage(complete) {
		return complete, ""
	}

	var brief strings.Builder

	brief.WriteString(head + "\n")

	for _, run := range runs {
		run.Error = ""
		run.Reason = ""
		brief.WriteString("\n" + formatRun(run))
	}

	return brief.String(), heading + name + full.String() + "\n"
}

func fitsTelegramMessage(text string) bool {
	units := 0
	for _, r := range text {
		units += utf16.RuneLen(r)
		if units > telegramMessageMax {
			return false
		}
	}

	return true
}

func writeRunNodes(out *strings.Builder, nodes []models.RunNodeTelemetry) {
	for _, node := range nodes {
		start := "—"
		if node.StartedAt != nil {
			start = node.StartedAt.Local().Format("02.01.2006 15:04:05.000")
		}

		fmt.Fprintf(out,
			"\n  %s · %s · %s · начало %s · %d мс",
			node.NodeID, node.Component, node.State, start, node.DurationMS)

		for _, stat := range node.Tables {
			fmt.Fprintf(
				out,
				"\n    Строк в таблице %s — %d",
				stat.Name,
				stat.Rows,
			)
		}

		for _, file := range node.Artifacts {
			fmt.Fprintf(
				out,
				"\n    Артефакт %s · %d Б",
				file.Name,
				file.Size,
			)
		}

		if detail := strings.TrimSpace(
			node.Code + " " + node.Message,
		); detail != "" {
			out.WriteString("\n    " + detail)
		}
	}
}

// formatRun форматирует один запуск отчёта для Telegram.
func formatRun(r models.Run) string {
	return html.EscapeString(runText(r))
}

func runText(r models.Run) string {
	icon := runStatusIcon[r.Status]
	start := r.StartedAt

	if start.IsZero() {
		start = r.CreatedAt
	}

	line := fmt.Sprintf(
		"%s · %s · %s %s",
		start.Local().Format("02.01 15:04"),
		r.Kind,
		icon,
		r.Status,
	)
	if !r.StartedAt.IsZero() && !r.FinishedAt.IsZero() {
		line += " · " + r.FinishedAt.Sub(r.StartedAt).
			Round(100*time.Millisecond).
			String()
	}

	if r.ID != uuid.Nil {
		line = fmt.Sprintf("#%s · %s", r.ID, line)
	}

	detail := r.Error
	if detail == "" {
		detail = r.Reason
	}

	if detail == "" {
		return line
	}

	if rs := []rune(detail); len(rs) > runErrMaxRunes {
		detail = string(rs[:runErrMaxRunes]) + "…"
	}

	return line + " · " + detail
}
