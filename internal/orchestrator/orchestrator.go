package orchestrator

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"maps"
	"time"

	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/pkg/logger"
	"support_bot/internal/pkg/secret"
)

// Ограничение ниже задаёт число одновременных генераций отчётов.
// ponytail: семафор фиксированного размера; при изменении числа воркеров
// генератора согласуйте с ним и это ограничение.
const (
	// maxInFlightGenerations ограничивает одновременную генерацию отчётов.
	maxInFlightGenerations = 8
)

// ReportLoader загружает отчёты по имени события и признаку активности.
type ReportLoader interface {
	// LoadByEvent загружает отчёт по имени события и при active требует активную запись.
	LoadByEvent(
		ctx context.Context,
		event string,
		active bool,
	) (*models.Report, error)
}

// SentMsgSaver сохраняет информацию об отправленном сообщении, чтобы deleter
// мог позже его удалить (например, сообщения в Telegram в конце дня).
type SentMsgSaver interface {
	// SaveTgMsg сохраняет отправленные сообщения для последующего удаления.
	SaveTgMsg(
		ctx context.Context,
		reportName string,
		msgs []models.SentMessage,
	) error
}

// RunRecorder записывает итог запуска отчёта в журнал (internal/runlog).
type RunRecorder interface {
	// Record записывает результат запуска отчёта.
	Record(ctx context.Context, run models.Run)
	// LastSuccessHash возвращает хеш данных последнего успешного запуска.
	LastSuccessHash(ctx context.Context, report string) (string, bool)
}

// MessageSender доставляет сообщение получателям и шлёт служебный текст в Telegram.
type MessageSender interface {
	// Send доставляет отчёт получателям и возвращает отправленные сообщения.
	Send(
		ctx context.Context,
		msg *models.Message,
	) ([]models.SentMessage, int, error)
	// TgText отправляет служебный текст в чат Telegram.
	TgText(ctx context.Context, chatID int64, text string) error
}

// Orchestrator принимает события отчётов, запускает генерацию и доставку, записывает результаты.
type Orchestrator struct {
	// EventC принимает события расписания и генерации отчётов.
	EventC chan models.Event
	// SpecialEventC принимает события разовой генерации отчётов.
	SpecialEventC chan models.SpecialEventForLK

	// DeleteC передаёт события удаления отправленных отчётов.
	DeleteC chan models.Event

	// rL загружает отчёты по событиям.
	rL ReportLoader
	// gen генерирует данные и файлы отчётов.
	gen *generator.Generator

	// snd доставляет готовые отчёты.
	snd MessageSender
	// sentMsgRepo сохраняет сведения об отправленных сообщениях.
	sentMsgRepo SentMsgSaver
	// runs записывает результаты запусков отчётов.
	runs RunRecorder

	// genSem ограничивает число одновременных генераций.
	genSem chan struct{}

	// log записывает ход работы и ошибки.
	log *slog.Logger
}

// New создаёт оркестратор с каналами событий и ограничением параллельной генерации.
func New(
	evC chan models.Event,
	specialEventC chan models.SpecialEventForLK,
	delC chan models.Event,
	rl ReportLoader,
	gen *generator.Generator,
	snd MessageSender,
	sentMsgRepo SentMsgSaver,
	runs RunRecorder,
	log *slog.Logger,
) *Orchestrator {
	l := log.With(slog.Any("module", "orchestrator"))

	return &Orchestrator{
		EventC:        evC,
		SpecialEventC: specialEventC,
		DeleteC:       delC,
		rL:            rl,
		gen:           gen,
		snd:           snd,
		sentMsgRepo:   sentMsgRepo,
		runs:          runs,
		genSem:        make(chan struct{}, maxInFlightGenerations),
		log:           l,
	}
}

// Start запускает обработку событий в отдельной горутине до отмены контекста.
func (o *Orchestrator) Start(ctx context.Context) {
	o.log.InfoContext(ctx, "starting...")

	go o.run(ctx)
}

// Generate выполняет разовую генерацию отчёта и возвращает первый экспорт.
// При отрицательной оценке условия или отсутствии экспортов возвращает
// [models.ErrNotFound].
func (o *Orchestrator) Generate(
	ctx context.Context,
	report models.Report,
) (models.Data, error) {
	_, data, approve, err := o.generate(ctx, report)
	if err != nil {
		return models.Data{}, err
	}

	if !approve || len(data) == 0 {
		return models.Data{}, models.ErrNotFound
	}

	return data[0], nil
}

// run обрабатывает события генерации и удаления из входных каналов до их закрытия или отмены контекста.
func (o *Orchestrator) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			o.log.InfoContext(ctx, "context cancelled. stopping")

			return

		case event, ok := <-o.EventC:
			if !ok {
				o.log.WarnContext(ctx, "event chan closed")

				return
			}

			// События расписания генерации и очистки приходят по одному каналу.
			switch event.Type {
			case models.EventTypeDeleteSentReport:
				o.processDelReportEvent(ctx, event.Name)

			default:
				o.processGenReportEvent(
					ctx,
					event.Name,
					true,
					nil,
					models.RunKindCron,
					"",
				)
			}

		case event, ok := <-o.SpecialEventC:
			if !ok {
				o.log.WarnContext(ctx, "event chan closed")

				return
			}

			// Специальный канал различает пробный, разовый и обычный запуск.
			switch event.Event.Type {
			case models.EventTypeGenReportForTG:
				kind := models.RunKindLK
				if event.Test {
					kind = models.RunKindTest
				}

				o.processGenReportEvent(
					ctx,
					event.Event.Name,
					false,
					&event.Recipient,
					kind,
					event.Period,
				)

			case models.EventTypeGenReport:
				o.processGenReportEvent(
					ctx,
					event.Event.Name,
					false,
					nil,
					models.RunKindManual,
					"",
				)

			default:
			}
		}
	}
}

// processGenReportEvent загружает отчет(ы), зарегистрированные на event, и
// доставляет каждый из них — вызывающий код не различает, какой канал или
// тип события это вызвал, кроме двух реально варьируемых параметров:
// затрагивает ли событие только активные отчеты, и опциональный override
// получателя для разового случая (например, "сгенерировать прямо сейчас для
// этого чата в ЛК").
func (o *Orchestrator) processGenReportEvent(
	ctx context.Context,
	event string,
	active bool,
	recipientOverride *models.Recipient,
	kind models.RunKind,
	period models.PeriodName,
) {
	reports, err := o.getReportByEvent(ctx, event, active)
	if err != nil {
		o.log.ErrorContext(ctx, "error loading report", slog.Any("error", err))

		return
	}

	for _, report := range reports {
		var chatID *int64

		// Пробный запуск админа экспортирует отчёт даже при ложном evaluate.
		report.IgnoreEvaluate = kind == models.RunKindTest
		report.Period = period

		if recipientOverride != nil {
			report.Recipients = []models.Recipient{*recipientOverride}

			if recipientOverride.Chat != nil {
				chatID = &recipientOverride.Chat.ChatID
			}
		}

		o.log.DebugContext(
			ctx,
			"sending report to generator",
			slog.Any("report", report.Name),
		)

		select {
		case o.genSem <- struct{}{}:
			go func(report models.Report) {
				defer func() { <-o.genSem }()

				o.generateAndDeliver(ctx, report, kind, chatID)
			}(report)

		case <-ctx.Done():
			return
		}
	}
}

// generate выполняет сбор, обработку и экспорт отчёта через общий генератор.
// Результат возвращается вызывающему коду для доставки или разового запроса.
func (o *Orchestrator) generate(
	ctx context.Context,
	report models.Report,
) (models.Dataset, []models.Data, bool, error) {
	ctx = logger.AppendCtx(ctx, slog.Any("report_name", report.Name))

	return o.gen.Generate(ctx, report)
}

// generateAndDeliver прогоняет отчет через общий пул воркеров генератора и,
// при положительной оценке, доставляет его получателям отчета. Запускается
// в отдельной горутине, чтобы занятый пул никогда не блокировал event loop.
// Итог запуска пишется в журнал ровно один раз.
func (o *Orchestrator) generateAndDeliver(
	ctx context.Context,
	report models.Report,
	kind models.RunKind,
	chatID *int64,
) {
	run := models.Run{
		ReportName: report.Name,
		Kind:       kind,
		Status:     models.RunStatusSuccess,
		ChatID:     chatID,
		StartedAt:  time.Now(),
	}

	defer func() {
		run.FinishedAt = time.Now()
		o.runs.Record(ctx, run)
	}()

	dataset, data, approve, err := o.generate(ctx, report)
	if err != nil {
		o.log.ErrorContext(ctx, "error create report", slog.Any("error", err))

		run.Status, run.Error = models.RunStatusFailed, err.Error()
		o.notifyTest(ctx, kind, chatID, errText(err))

		return
	}

	if !approve {
		if kind != models.RunKindTest {
			run.Status, run.Reason = models.RunStatusSkipped, "evaluate"

			return
		}

		// Пробный запуск доставляется и при ложном условии.
		run.Reason = "evaluate_false"
	}

	if kind != models.RunKindTest && kind != models.RunKindLK {
		hash := dataset.Hash()

		run.DataHash = hash

		if hash == "" {
			o.log.WarnContext(
				ctx,
				"dataset is not marshalable, dedup skipped",
				slog.String("report", report.Name),
			)
		}

		if report.Dedup && kind == models.RunKindCron && hash != "" {
			if prev, ok := o.runs.LastSuccessHash(
				ctx,
				report.Name,
			); ok &&
				prev == hash {
				o.log.InfoContext(
					ctx,
					"data unchanged, send skipped",
					slog.String("report", report.Name),
				)

				run.Status, run.Reason = models.RunStatusSkipped, models.RunReasonDuplicate

				return
			}
		}
	}

	delivered, err := o.deliver(ctx, report, dataset, data)
	if err != nil {
		o.log.ErrorContext(
			ctx,
			"error delivering report",
			slog.Any("error", err),
		)

		run.Status, run.Error = models.RunStatusFailed, err.Error()
		if delivered > 0 {
			run.Status = models.RunStatusPartial
		}

		o.notifyTest(ctx, kind, chatID, errText(err))

		return
	}

	evalLine := "🧪 evaluate = true"
	if !approve {
		evalLine = "🧪 evaluate = false — по расписанию отчёт не был бы отправлен"
	}

	o.notifyTest(ctx, kind, chatID, evalLine)
}

// errText — текст ошибки для чата: до 500 символов (по рунам), с экранированием HTML.
func errText(err error) string {
	// Redact до обрезки, иначе обрезка может разрезать секрет.
	r := []rune(secret.Redact(err.Error()))
	if len(r) > 500 {
		r = r[:500]
	}

	return "❌ " + html.EscapeString(string(r))
}

// notifyTest шлёт служебную строку в чат админа при пробном запуске.
func (o *Orchestrator) notifyTest(
	ctx context.Context,
	kind models.RunKind,
	chatID *int64,
	text string,
) {
	if kind != models.RunKindTest || chatID == nil {
		return
	}

	if err := o.snd.TgText(ctx, *chatID, text); err != nil {
		o.log.WarnContext(
			ctx,
			"test run note send failed",
			slog.Any("error", err),
		)
	}
}

// deliver отправляет сгенерированный отчет настроенным получателям и
// сохраняет состояние отправленных сообщений. Возвращает число получателей,
// которым отправка прошла без ошибки, и ошибку отправки (если была).
func (o *Orchestrator) deliver(
	ctx context.Context,
	report models.Report,
	data models.Dataset,
	res []models.Data,
) (int, error) {
	l := o.log

	if len(report.Recipients) == 0 {
		l.ErrorContext(ctx, "empty targets list")

		return 0, errors.New("empty targets list")
	}

	// Достаем "_meta" лист из данных, для использования в шаблоне email
	addMeta := make(map[string]any)
	meta, ok := data["_meta"]

	if ok {
		for _, d := range meta {
			maps.Insert(addMeta, maps.All(d))
		}
	}

	l.InfoContext(
		ctx,
		"meta",
		slog.Any("meta", addMeta),
		slog.Any("_meta", data["_meta"]),
	)

	msg := models.NewMessage(report.Name, res, addMeta, report.Recipients...)

	resMsg, delivered, sendErr := o.snd.Send(ctx, msg)
	if sendErr != nil {
		l.ErrorContext(
			ctx,
			"error while send message",
			slog.Any("error", sendErr),
		)
	}

	if len(resMsg) == 0 {
		l.InfoContext(ctx, "report generated")

		return delivered, sendErr
	}

	l.InfoContext(
		ctx,
		"saving message to database",
		slog.Any("report", report.Name),
		slog.Any("message", resMsg),
	)

	if err := o.sentMsgRepo.SaveTgMsg(ctx, msg.ReportName, resMsg); err != nil {
		l.WarnContext(ctx, "result msg save failed", slog.Any("error", err))
	}

	return delivered, sendErr
}

// processDelReportEvent передаёт событие очистки ранее доставленных сообщений обработчику удаления.
func (o *Orchestrator) processDelReportEvent(
	ctx context.Context,
	event string,
) {
	select {
	case <-ctx.Done():
		o.log.InfoContext(ctx, "context cancelled. stopping")

		return

	case o.DeleteC <- models.Event{Name: event, Type: models.EventTypeDeleteSentReport}:
		o.log.InfoContext(ctx, "sending delete event to deleter")
	}
}

// getReportByEvent загружает отчёты, связанные с событием, и возвращает их для генерации.
func (o *Orchestrator) getReportByEvent(
	ctx context.Context,
	event string,
	active bool,
) ([]models.Report, error) {
	l := o.log.With(slog.Any("event", event))
	l.DebugContext(ctx, "getting report by event")

	l.DebugContext(ctx, "cache miss, loading report")

	reports, err := o.rL.LoadByEvent(ctx, event, active)
	if err != nil {
		l.ErrorContext(
			ctx,
			"error while loading report",
			slog.Any("error", err),
		)

		return nil, err
	}

	if !active {
		return []models.Report{*reports}, nil
	}

	l.DebugContext(ctx, "reports loaded", slog.Any("reports_count", 1))

	return []models.Report{*reports}, nil
}
