package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"slices"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/export/layout"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/runqueue"

	"github.com/google/uuid"
)

// ReportLoader загружает актуальные настройки принятого запуска.
type ReportLoader interface {
	LoadQueuedRun(context.Context, sqlcgen.Run) (*models.Report, error)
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

// RunRecorder публикует итоги исполненных запусков.
type RunRecorder interface {
	Finished(context.Context, models.Run)
	LastSuccessHash(context.Context, string) (string, bool)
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

	// log записывает ход работы и ошибки.
	log *slog.Logger
}

// New создаёт оркестратор с каналами событий и ограничением параллельной генерации.
func New(
	evC chan models.Event,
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
		EventC:      evC,
		DeleteC:     delC,
		rL:          rl,
		gen:         gen,
		snd:         snd,
		sentMsgRepo: sentMsgRepo,
		runs:        runs,
		log:         l,
	}
}

// Start запускает обработку событий в отдельной горутине до отмены контекста.
func (o *Orchestrator) Start(ctx context.Context) {
	o.log.InfoContext(ctx, "starting...")

	go o.run(ctx)
}

// Generate выполняет разовую генерацию и возвращает первый экспорт.
func (o *Orchestrator) Generate(
	ctx context.Context,
	report models.Report,
) (models.Data, error) {
	data, _, err := o.generateFile(ctx, report, models.RunKindWeb)

	return data, err
}

func (o *Orchestrator) generateFile(
	ctx context.Context,
	report models.Report,
	kind models.RunKind,
) (models.Data, models.Run, error) {
	run := models.Run{
		ID:         report.RunID,
		ReportID:   report.ID,
		ReportName: report.Name,
		Kind:       kind,
		Status:     models.RunStatusSuccess,
		StartedAt:  time.Now(),
	}

	result, err := o.generate(ctx, report, &run)
	if err != nil {
		run.Status, run.Error = models.RunStatusFailed, reportRunError(err)

		return models.Data{}, run, err
	}

	if !result.Approved || len(result.Files) == 0 {
		run.Status, run.Reason = models.RunStatusSkipped, "evaluate"
		if result.Approved {
			run.Status, run.Reason = models.RunStatusFailed, "no_artifacts"
		}

		return models.Data{}, run, models.ErrNotFound
	}

	if result.Pipeline != nil && result.Pipeline.Partial() {
		run.Status, run.Error = models.RunStatusPartial, reportRunError(
			result.Pipeline.OutputError(),
		)
	}

	return result.Files[0], run, nil
}

// GeneratePublic исполняет внешний запрос в долговечной очереди.
func (o *Orchestrator) GeneratePublic(
	ctx context.Context,
	executor *runqueue.Executor,
	token uuid.UUID,
	report models.Report,
) (models.Data, error) {
	var (
		data        models.Data
		generateErr error
	)

	err := executor.Public(
		ctx,
		token,
		report,
		func(ctx context.Context, queued sqlcgen.Run) runqueue.Result {
			report.RunID = uuid.UUID(queued.ID.Bytes)

			var outcome models.Run

			data, outcome, generateErr = o.generateFile(
				ctx,
				report,
				models.RunKindPublic,
			)
			outcome.StartedAt = queued.StartedAt.Time

			return o.result(outcome)
		},
	)
	if err != nil {
		return models.Data{}, err
	}

	return data, generateErr
}

func (o *Orchestrator) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-o.EventC:
			if !ok {
				return
			}

			if event.Type == models.EventTypeDeleteSentReport {
				o.processDelReportEvent(ctx, event.Name)
			}
		}
	}
}

// HandleQueuedRun выполняет принятый отчёт в слоте очереди.
func (o *Orchestrator) HandleQueuedRun(
	ctx context.Context,
	queued sqlcgen.Run,
) runqueue.Result {
	run := models.Run{
		ID: uuid.UUID(
			queued.ID.Bytes,
		),
		ReportID:  uuid.UUID(queued.ReportID.Bytes),
		Kind:      models.RunKind(queued.Kind),
		StartedAt: queued.StartedAt.Time,
	}
	if queued.ReportName != nil {
		run.ReportName = *queued.ReportName
	}

	report, err := o.rL.LoadQueuedRun(ctx, queued)
	switch {
	case errors.Is(err, models.ErrNotFound):
		run.Status = models.RunStatusCancelled
		run.ErrorCode = "report_unavailable"
		run.Error = "Отчёт больше недоступен."

		return o.result(run)

	case err != nil:
		o.log.ErrorContext(ctx, "load queued report", slog.Any("error", err))

		run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "report_load_failed", "Не удалось загрузить отчёт."

		return o.result(run)
	}

	var snapshot runqueue.BotSnapshot

	if len(queued.Snapshot) > 0 {
		if err := json.Unmarshal(queued.Snapshot, &snapshot); err != nil {
			run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "invalid_snapshot", "Не удалось прочитать параметры запуска."

			return o.result(run)
		}
	}

	report.RunID = run.ID
	report.IgnoreEvaluate = run.Kind == models.RunKindTest
	report.Period = snapshot.Period

	if snapshot.ChatID != nil {
		report.Recipients = []models.Recipient{
			{
				Name: "Telegram",
				Type: models.TelegramRecipient,
				Chat: &models.Chat{
					ChatID:   *snapshot.ChatID,
					Type:     "private",
					IsActive: true,
					ChType:   models.ChatTypeTg,
				},
			},
		}
	}

	run = o.generateAndDeliver(ctx, *report, run.Kind, snapshot.ChatID)
	run.StartedAt = queued.StartedAt.Time

	return o.result(run)
}

func (o *Orchestrator) result(run models.Run) runqueue.Result {
	code, message := run.ErrorCode, run.Error
	if run.Status.IsFailure() {
		if code == "" {
			code = "run_failed"
			if run.Reason != "" {
				code = run.Reason
			}
		}

		if message == "" {
			message = "Запуск завершился с ошибкой."
		}
	}

	return runqueue.Result{
		State:        string(run.Status),
		ErrorCode:    code,
		ErrorMessage: message,
		SkipReason:   run.Reason,
		DataHash:     run.DataHash,
		Nodes:        run.Nodes,
		AfterCommit: func(ctx context.Context, finished time.Time, result runqueue.Result) {
			run.Status = models.RunStatus(result.State)
			run.Error, run.ErrorCode, run.Reason = result.ErrorMessage, result.ErrorCode, result.SkipReason
			run.FinishedAt = finished
			o.runs.Finished(ctx, run)
		},
	}
}

// generate выполняет сбор, обработку и экспорт внутри слота очереди.
func (o *Orchestrator) generate(
	ctx context.Context,
	report models.Report,
	run *models.Run,
) (generator.Result, error) {
	result, err := o.gen.Execute(ctx, report)
	if result.Pipeline != nil {
		run.Nodes = result.Pipeline.Telemetry
	}

	return result, err
}

func reportRunError(err error) string {
	if failure, ok := errors.AsType[*pipeline.NodeError](err); ok {
		safeFailure := *failure

		safeFailure.Message = "Ошибка выполнения узла отчёта."

		return safeFailure.Error()
	}

	return "Не удалось выполнить отчёт."
}

// generateAndDeliver исполняет отчёт и при положительной оценке выполняет доставку.
func (o *Orchestrator) generateAndDeliver(
	ctx context.Context,
	report models.Report,
	kind models.RunKind,
	chatID *int64,
) (run models.Run) {
	run = models.Run{
		ID: report.RunID, ReportID: report.ID,
		ReportName: report.Name,
		Kind:       kind,
		Status:     models.RunStatusSuccess,
		ChatID:     chatID,
		StartedAt:  time.Now(),
	}

	result, err := o.generate(ctx, report, &run)
	if err != nil {
		o.log.ErrorContext(ctx, "error create report", slog.Any("error", err))

		run.Status, run.Error = models.RunStatusFailed, reportRunError(err)
		o.notifyTest(ctx, kind, chatID, errText(err))

		return run
	}

	if !result.Approved {
		if kind != models.RunKindTest {
			run.Status, run.Reason = models.RunStatusSkipped, "evaluate"

			return run
		}

		// Пробный запуск доставляется и при ложном условии.
		run.Reason = "evaluate_false"
	}

	var outputErr error

	if result.Pipeline != nil {
		outputErr = result.Pipeline.OutputError()
		if outputErr != nil {
			run.Status, run.Error = models.RunStatusPartial, reportRunError(
				outputErr,
			)
		}

		if !o.canDeliverGraph(ctx, result.Files, report.Recipients, &run) {
			return run
		}
	}

	if o.isDuplicate(ctx, report, result, &run) {
		if outputErr == nil {
			run.Status = models.RunStatusSkipped
		}

		run.Reason = models.RunReasonDuplicate

		return run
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
			run.Error += "\n" + reportRunError(outputErr)
		}

		if delivered > 0 || outputErr != nil {
			run.Status = models.RunStatusPartial
		}

		o.notifyTest(ctx, kind, chatID, errText(failure))

		return run
	}

	evalLine := "🧪 evaluate = true"
	switch {
	case outputErr != nil:
		evalLine = errText(outputErr)
	case report.IgnoreEvaluate:
		evalLine = "🧪 Условие отчёта пропущено в пробном запуске"
	case !result.Approved:
		evalLine = "🧪 evaluate = false — по расписанию отчёт не был бы отправлен"
	}

	o.notifyTest(ctx, kind, chatID, evalLine)

	return run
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
		if run.Kind == models.RunKindCron &&
			run.Status == models.RunStatusSuccess &&
			!slices.ContainsFunc(files, func(file models.Data) bool {
				return file.Format == layout.FormatHTML
			}) {
			run.Status, run.Reason = models.RunStatusSkipped, "no_recipients"
		}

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
