package tgbot

import (
	"slices"
	"strings"
	"time"

	"support_bot/internal/metrics"
	"support_bot/internal/tg_bot/handlers"

	"github.com/mymmrac/telego"
	th "github.com/mymmrac/telego/telegohandler"
)

const (
	// labelOther обозначает обновления, которые не входят в известные категории метрик.
	labelOther    = "other"
	labelCallback = "callback"
)

// Метки отчётов сохраняют названия действий при смене формата callback.
var reportCallbackLabels = map[string]string{
	handlers.ReportGenerate: "report_gen",
	handlers.ReportSelect:   "admin_report_select",
	handlers.ReportManual:   "report_resend",
	handlers.ReportGet:      "report_get",
	handlers.ReportJournal:  "report_runs",
}

// updateLabels maps an update to bounded (type, command) metric labels.
func updateLabels(u telego.Update) (typ, command string) {
	switch {
	case u.Message != nil:
		cmd, ok := strings.CutPrefix(u.Message.Text, "/")
		if !ok {
			return "message", labelOther
		}

		if i := strings.IndexAny(cmd, " @"); i >= 0 {
			cmd = cmd[:i]
		}

		if !slices.Contains(botCommands, cmd) {
			cmd = labelOther
		}

		return "message", cmd

	case u.CallbackQuery != nil:
		prefix, _, _ := strings.Cut(u.CallbackQuery.Data, ";")
		if action, ok := reportCallbackLabels[prefix]; ok {
			return labelCallback, action
		}

		for _, c := range botCallbacks {
			if strings.HasPrefix(u.CallbackQuery.Data, c) {
				return labelCallback, c
			}
		}

		return labelCallback, labelOther
	}

	return labelOther, labelOther
}

// metricsMiddleware считает входящие обновления Telegram по типу и команде.
func metricsMiddleware(ctx *th.Context, u telego.Update) error {
	start := time.Now()
	err := ctx.Next(u)

	status := "ok"
	if err != nil {
		status = "error"
	}

	typ, command := updateLabels(u)
	metrics.BotUpdates.WithLabelValues(typ, command, status).Inc()
	metrics.BotUpdateDuration.WithLabelValues(typ).
		Observe(time.Since(start).Seconds())

	return err
}
