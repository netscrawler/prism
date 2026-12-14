package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"maps"
	"slices"
	"time"

	"support_bot/internal/export/layout"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/pkg/logger"
	"support_bot/internal/pkg/secret"
)

// Ограничение ниже задаёт число одновременных генераций отчётов.
// ponytail: семафор фиксированного размера; при изменении числа воркеров
// генератора согласуйте с ним и это ограничение.
const (
	// maxInFlightGenerations ограничивает одновременную генерацию отчётов.
	maxInFlightGenerations = 8
	runRecordTimeout       = 5 * time.Second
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
	// ReserveID выделяет идентификатор запуска до исполнения графа.
	ReserveID(ctx context.Context) (int64, error)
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
	run := models.Run{
		ReportName: report.Name,
		Kind:       models.RunKindWeb,
		Status:     models.RunStatusSuccess,
		StartedAt:  time.Now(),
	}
	if len(report.DSL) > 0 {
		defer o.recordRun(ctx, &run)
	}

	result, err := o.generate(ctx, report, &run)
	if err != nil {
		run.Status, run.Error = models.RunStatusFailed, reportRunError(
			report,
			err,
		)

		return models.Data{}, err
	}

	if !result.Approved || len(result.Files) == 0 {
		run.Status, run.Reason = models.RunStatusSkipped, "evaluate"
		if result.Approved {
			run.Status, run.Reason = models.RunStatusFailed, "no_artifacts"
		}

		return models.Data{}, models.ErrNotFound
	}

	if result.Pipeline != nil && result.Pipeline.Partial() {
		run.Status, run.Error = models.RunStatusPartial, reportRunError(
			report,
			result.Pipeline.OutputError(),
		)
	}

	return result.Files[0], nil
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
	run *models.Run,
) (generator.Result, error) {
	if len(report.DSL) == 0 {
		ctx = logger.AppendCtx(ctx, slog.Any("report_name", report.Name))

		return o.gen.Generate(ctx, report)
	}

	runID, err := o.runs.ReserveID(ctx)
	if err != nil {
		return generator.Result{}, fmt.Errorf("reserve report run ID: %w", err)
	}

	run.ID = runID
	report.RunID = runID

	result, err := o.gen.Generate(ctx, report)

	if result.Pipeline != nil {
		run.Nodes = result.Pipeline.Telemetry
	}

	return result, err
}

func (o *Orchestrator) recordRun(ctx context.Context, run *models.Run) {
	run.FinishedAt = time.Now()
	if run.ID != 0 {
		recordCtx, cancel := context.WithTimeout(
			context.WithoutCancel(ctx),
			runRecordTimeout,
		)
		defer cancel()

		o.runs.Record(recordCtx, *run)

		return
	}

	o.runs.Record(ctx, *run)
}

func reportRunError(report models.Report, err error) string {
	if len(report.DSL) == 0 {
		return err.Error()
	}

	if failure, ok := errors.AsType[*pipeline.NodeError](err); ok {
		safeFailure := *failure

		safeFailure.Message = "Ошибка выполнения узла отчёта."

		return safeFailure.Error()
	}

	return "Не удалось выполнить отчёт."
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

	defer o.recordRun(ctx, &run)

	result, err := o.generate(ctx, report, &run)
	if err != nil {
		o.log.ErrorContext(ctx, "error create report", slog.Any("error", err))

		run.Status, run.Error = models.RunStatusFailed, reportRunError(
			report,
			err,
		)
		o.notifyTest(ctx, kind, chatID, errText(err))

		return
	}

	if !result.Approved {
		if kind != models.RunKindTest {
			run.Status, run.Reason = models.RunStatusSkipped, "evaluate"

			return
		}

		// Пробный запуск доставляется и при ложном условии.
		run.Reason = "evaluate_false"
	}

	var outputErr error

	if result.Pipeline != nil {
		outputErr = result.Pipeline.OutputError()
		if outputErr != nil {
			run.Status, run.Error = models.RunStatusPartial, reportRunError(
				report,
				outputErr,
			)
		}

		if !o.canDeliverGraph(ctx, result.Files, report.Recipients, &run) {
			return
		}
	}

	if o.isDuplicate(ctx, report, result, &run) {
		if outputErr == nil {
			run.Status = models.RunStatusSkipped
		}

		run.Reason = models.RunReasonDuplicate

		return
	}

	delivered, err := o.deliver(ctx, report, result)
	if err != nil {
		o.log.ErrorContext(
			ctx,
			"error delivering report",
			slog.Any("error", err),
		)

		failure := errors.Join(outputErr, err)

		run.Status, run.Error = models.RunStatusFailed, err.Error()
		if outputErr != nil {
			run.Error += "\n" + reportRunError(report, outputErr)
		}

		if delivered > 0 || outputErr != nil {
			run.Status = models.RunStatusPartial
		}

		o.notifyTest(ctx, kind, chatID, errText(failure))

		return
	}

	evalLine := "🧪 evaluate = true"
	switch {
	case outputErr != nil:
		evalLine = errText(outputErr)
	case result.Pipeline != nil && report.IgnoreEvaluate:
		evalLine = "🧪 Условие отчёта пропущено в пробном запуске"
	case !result.Approved:
		evalLine = "🧪 evaluate = false — по расписанию отчёт не был бы отправлен"
	}

	o.notifyTest(ctx, kind, chatID, evalLine)
}

func (o *Orchestrator) isDuplicate(
	ctx context.Context,
	report models.Report,
	result generator.Result,
	run *models.Run,
) bool {
	if run.Kind == models.RunKindTest || run.Kind == models.RunKindLK {
		return false
	}

	run.DataHash = result.DataHash()
	if run.DataHash == "" {
		o.log.WarnContext(ctx, "dataset is not marshalable, dedup skipped")

		return false
	}

	if !report.Dedup || run.Kind != models.RunKindCron {
		return false
	}

	previous, found := o.runs.LastSuccessHash(ctx, report.Name)
	if found && previous == run.DataHash {
		o.log.InfoContext(ctx, "data unchanged, send skipped")

		return true
	}

	return false
}

func (o *Orchestrator) canDeliverGraph(
	ctx context.Context,
	files []models.Data,
	recipients []models.Recipient,
	run *models.Run,
) bool {
	if len(files) == 0 {
		run.Status, run.Error = models.RunStatusFailed, "Выходы отчёта не сформировали артефактов."

		return false
	}

	if len(recipients) == 0 {
		return false
	}

	if slices.ContainsFunc(
		files,
		func(file models.Data) bool { return file.Format != layout.FormatHTML },
	) {
		return true
	}

	if run.Status == models.RunStatusSuccess {
		run.Status, run.Reason = models.RunStatusSkipped, "nothing_to_deliver"
	}

	o.notifyTest(
		ctx,
		run.Kind,
		run.ChatID,
		"❌ Нет артефактов для отправки в чат",
	)

	return false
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
	result generator.Result,
) (int, error) {
	l := o.log

	if len(report.Recipients) == 0 {
		l.ErrorContext(ctx, "empty targets list")

		return 0, errors.New("empty targets list")
	}

	meta := deliveryMeta(result)
	if result.Pipeline == nil {
		l.InfoContext(
			ctx,
			"meta",
			slog.Any("meta", meta),
			slog.Any("_meta", result.Dataset["_meta"]),
		)
	}

	msg := models.NewMessage(
		report.Name,
		result.Files,
		meta,
		report.Recipients...)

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

// deliveryMeta извлекает поля таблицы _meta для шаблона письма.
func deliveryMeta(result generator.Result) map[string]any {
	values := make(map[string]any)
	if result.Pipeline == nil {
		for _, row := range result.Dataset["_meta"] {
			maps.Insert(values, maps.All(row))
		}

		return values
	}

	if meta := result.Pipeline.FinalTables["_meta"]; meta != nil {
		for _, row := range meta.Rows {
			for i, column := range meta.Columns {
				values[column.Name] = row[i]
			}
		}
	}

	return values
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
