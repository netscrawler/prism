package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"slices"
	"strings"
	"time"

	"prism/internal/artifact"
	"prism/internal/db/sqlcgen"
	"prism/internal/delivery/guard"
	"prism/internal/delivery/intent"
	"prism/internal/dsl"
	"prism/internal/export/layout"
	"prism/internal/generator"
	"prism/internal/metrics"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/pkg/logger"
	"prism/internal/pkg/secret"
	"prism/internal/runqueue"

	"github.com/google/uuid"
)

// RunRecorder публикует итоги исполненных запусков.
type RunRecorder interface {
	Finished(context.Context, models.Run)
	LastSuccessHash(context.Context, string) (string, bool, error)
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

type reportGenerator interface {
	Execute(
		context.Context,
		models.Report,
		*pipeline.Snapshot,
	) (generator.Result, error)
}

// Orchestrator принимает события отчётов, запускает генерацию и доставку, записывает результаты.
type Orchestrator struct {
	// EventC принимает события очистки по расписанию.
	EventC chan models.Event

	// DeleteC передаёт события удаления отправленных отчётов.
	DeleteC chan models.Event

	// gen генерирует данные и файлы отчётов.
	gen       reportGenerator
	previewer *generator.Generator
	samples   sourceSamples

	// snd доставляет готовые отчёты.
	snd MessageSender
	// runs записывает результаты запусков отчётов.
	runs RunRecorder

	// log записывает ход работы и ошибки.
	log               *slog.Logger
	artifacts         *artifact.Store
	deliveryJournal   *sqlcgen.Queries
	artifactRetention time.Duration
	maxResultBytes    int64
}

// New связывает генерацию, доставку и журнал запусков с каналами очистки.
func New(
	evC chan models.Event,
	delC chan models.Event,
	gen *generator.Generator,
	snd MessageSender,
	runs RunRecorder,
	log *slog.Logger,
) *Orchestrator {
	l := log.With(slog.Any("module", "orchestrator"))

	return &Orchestrator{
		EventC:    evC,
		DeleteC:   delC,
		gen:       gen,
		previewer: gen,
		snd:       snd,
		runs:      runs,
		log:       l,
	}
}

// Start запускает обработку событий в отдельной горутине до отмены контекста.
func (o *Orchestrator) Start(ctx context.Context) {
	o.log.InfoContext(ctx, "starting...")

	go o.run(ctx)
}

// SetArtifactStorage configures output limits and retention before starting runs.
func (o *Orchestrator) SetArtifactStorage(
	store *artifact.Store, retention time.Duration, maxResultBytes int64,
) {
	o.artifacts, o.artifactRetention, o.maxResultBytes = store, retention, maxResultBytes
}

func (o *Orchestrator) generateFile(
	ctx context.Context,
	report models.Report,
	kind models.RunKind,
	snapshot *pipeline.Snapshot,
) (models.Data, models.Run, error) {
	run := models.Run{
		ID:         report.RunID,
		ReportID:   report.ID,
		ReportName: report.Name,
		Kind:       kind,
		Status:     models.RunStatusSuccess,
		StartedAt:  time.Now(),
	}

	result, err := o.generate(ctx, report, &run, snapshot)
	if ctxErr := ctx.Err(); ctxErr != nil {
		if kind != models.RunKindPublic {
			o.retainStopped(ctx, report, result, &run, err)
		}

		run.Status = models.RunStatusFailed
		run.ErrorCode, run.Error = reportRunError(errors.Join(ctxErr, err))

		return models.Data{}, run, ctxErr
	}

	if checkErr := guard.Check(ctx); checkErr != nil {
		if kind != models.RunKindPublic {
			o.retainStopped(ctx, report, result, &run, err)
		}

		return models.Data{}, run, checkErr
	}

	if err != nil {
		run.Status = models.RunStatusFailed
		run.ErrorCode, run.Error = reportRunError(err)

		return models.Data{}, run, err
	}

	if !result.Approved {
		run.Status, run.Reason = models.RunStatusSkipped, models.RunReasonEvaluate

		return models.Data{}, run, models.ErrNotFound
	}

	if len(result.Files) == 0 {
		run.Status = models.RunStatusFailed
		run.ErrorCode, run.Error = "no_artifacts", "Выходы отчёта не сформировали артефактов."

		return models.Data{}, run, models.ErrNotFound
	}

	if kind != models.RunKindPublic {
		if err := o.publishArtifacts(ctx, run.ID, result); err != nil {
			failArtifactPublication(&run, err)

			return models.Data{}, run, err
		}
	}

	if err := ctx.Err(); err != nil {
		return models.Data{}, run, err
	}

	effects := runEffects{publishedArtifacts: len(result.Files)}
	if result.Pipeline != nil {
		effects.outputErr = result.Pipeline.OutputError()
	}

	run.Status = effects.status(kind, true)
	if effects.outputErr != nil {
		run.ErrorCode, run.Error = reportRunError(effects.outputErr)
	}

	if kind == models.RunKindPublic && !report.PublicLegacy &&
		len(result.Files) > 1 {
		data, err := o.publicArchive(ctx, report.Name, result.Files)
		if err != nil {
			failArtifactPublication(&run, err)

			return models.Data{}, run, err
		}

		return data, run, nil
	}

	return result.Files[0], run, nil
}

// SetDeliveryJournal enables durable delivery intents for queued report runs.
func (o *Orchestrator) SetDeliveryJournal(q *sqlcgen.Queries) {
	o.deliveryJournal = q
}

// GeneratePublic исполняет внешний запрос в долговечной очереди.
func (o *Orchestrator) GeneratePublic(
	ctx context.Context,
	executor *runqueue.Executor,
	report models.Report,
	admit runqueue.PublicAdmission,
) (models.Data, error) {
	if len(report.PublicOutputs) == 0 ||
		!report.PublicLegacy && len(report.PublicOutputs) != 1 {
		return models.Data{}, models.ErrNotFound
	}

	var (
		data        models.Data
		generateErr error
	)

	err := executor.Public(
		ctx,
		report,
		admit,
		func(ctx context.Context, queued sqlcgen.Run) runqueue.Result {
			report.RunID = uuid.UUID(queued.ID.Bytes)

			var outcome models.Run

			data, outcome, generateErr = o.generateFile(
				ctx,
				report,
				models.RunKindPublic,
				nil,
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

// PrepareQueuedRun связывает загрузку в транзакции claim с исполнением или отказом.
func (o *Orchestrator) PrepareQueuedRun(
	load func(context.Context, *sqlcgen.Queries, sqlcgen.Run) (runqueue.PreparedRun, error),
	authorize func(context.Context, sqlcgen.Run, *int64) error,
) runqueue.PrepareHandler {
	return func(ctx context.Context, tx *sqlcgen.Queries, row sqlcgen.Run) runqueue.Preparation {
		prepared, err := load(ctx, tx, row)
		if errors.Is(err, runqueue.ErrDependencyChanged) ||
			errors.Is(err, models.ErrNotFound) {
			failure := o.handlePreparedRun(ctx, row, prepared, err)

			return runqueue.Preparation{Failure: &failure}
		}

		return runqueue.Preparation{
			Handle: func(ctx context.Context, row sqlcgen.Run) runqueue.Result {
				if authorize != nil && err == nil {
					ctx = guard.WithCheck(ctx, func(ctx context.Context) error {
						return authorize(ctx, row, prepared.TelegramChat)
					})
				}

				return o.handlePreparedRun(ctx, row, prepared, err)
			},
		}
	}
}

// handlePreparedRun выполняет отчёт, подготовленный транзакцией выбора запуска.
func (o *Orchestrator) handlePreparedRun(
	ctx context.Context,
	queued sqlcgen.Run,
	prepared runqueue.PreparedRun,
	loadErr error,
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

	switch {
	case errors.Is(loadErr, models.ErrNotFound):
		run.Status = models.RunStatusCancelled
		run.ErrorCode = "report_unavailable"
		run.Error = "Отчёт больше недоступен."

		return o.result(run)

	case errors.Is(loadErr, runqueue.ErrDependencyChanged):
		run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "dependency_changed", "Подключение или секрет изменились до запуска."

		return o.result(run)

	case errors.Is(loadErr, runqueue.ErrInvalidSnapshot):
		run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "invalid_snapshot", "Не удалось прочитать параметры запуска."

		return o.result(run)

	case loadErr != nil:
		o.log.ErrorContext(
			ctx,
			"load queued report",
			slog.Any("error", loadErr),
		)

		run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "report_load_failed", "Не удалось загрузить отчёт."

		return o.result(run)
	}

	if run.Kind == models.RunKindPreview {
		o.preview(ctx, prepared, &run)
		applyAuthorizationOutcome(ctx, &run)

		return o.result(run)
	}

	if run.Kind == models.RunKindView {
		view := o.view(ctx, prepared, &run)
		applyAuthorizationOutcome(ctx, &run)

		result := o.result(run)

		result.View = view

		return result
	}

	report := prepared.Report

	report.RunID = run.ID

	chatID := prepared.TelegramChat

	if prepared.Graph == nil {
		// В снимках без DSL период и чат хранятся в формате BotSnapshot.
		var err error

		chatID, err = queuedRecipient(report, queued.Snapshot)
		if err != nil {
			run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "invalid_snapshot", "Не удалось прочитать параметры запуска."

			return o.result(run)
		}
	}

	if chatID != nil {
		prepared.Destinations = nil
	}

	if prepared.FileOnly {
		//nolint:errcheck,gosec // generateFile уже записывает ошибку в итог запуска.
		_, run, _ = o.generateFile(ctx, *report, run.Kind, prepared.Graph)
	} else {
		if o.deliveryJournal != nil {
			var location *time.Location

			if prepared.Graph != nil {
				location = prepared.Graph.Location
			}

			ctx = intent.WithRun(
				ctx,
				o.deliveryJournal,
				run.ID,
				prepared.RecipientIDs,
				prepared.Destinations,
				location,
			)
		}

		run = o.generateAndDeliver(
			ctx,
			*report,
			run.Kind,
			chatID,
			prepared.Graph,
		)
	}

	applyAuthorizationOutcome(ctx, &run)

	run.StartedAt = queued.StartedAt.Time

	return o.result(run)
}

func applyAuthorizationOutcome(ctx context.Context, run *models.Run) {
	if run.Status == models.RunStatusInterrupted {
		return
	}

	confirmed, err := guard.Outcome(ctx)
	if err == nil {
		return
	}

	run.Reason, run.DataHash = "", ""
	if !errors.Is(err, models.ErrNotFound) {
		run.Status, run.ErrorCode, run.Error = models.RunStatusInterrupted, "authorization_failed", "Не удалось проверить право на запуск."

		return
	}

	run.Status, run.ErrorCode, run.Error = models.RunStatusCancelled, "report_unavailable", "Отчёт больше недоступен."
	if confirmed || intent.Confirmed(ctx) > 0 {
		run.Status = models.RunStatusPartial
	}
}

func queuedRecipient(report *models.Report, raw []byte) (*int64, error) {
	var snapshot runqueue.BotSnapshot

	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &snapshot); err != nil {
			return nil, err
		}
	}

	report.Period = snapshot.Period
	if snapshot.ChatID != nil {
		report.Recipients = []models.Recipient{
			runqueue.TelegramRecipient(*snapshot.ChatID),
		}
	}

	return snapshot.ChatID, nil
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
	snapshot *pipeline.Snapshot,
) (generator.Result, error) {
	if run.Kind == models.RunKindTest {
		report.IgnoreEvaluate = true
	}

	started := time.Now()
	result, err := o.gen.Execute(ctx, report, snapshot)

	metrics.ReportGenerationDuration.WithLabelValues(string(run.Kind)).
		Observe(time.Since(started).Seconds())

	if result.Pipeline != nil {
		run.Nodes = result.Pipeline.Telemetry
	}

	if exceedsResultLimit(result, o.maxResultBytes) {
		return result, errors.Join(err, errResultTooLarge)
	}

	return result, err
}

func reportRunError(err error) (code, message string) {
	switch {
	case errors.Is(err, errResultTooLarge):
		return "result_too_large", "Превышен размер результата запуска."
	case errors.Is(err, pipeline.ErrWorkspaceLimit):
		return "workspace_limit_exceeded", "Превышен размер рабочего каталога запуска."
	case errors.Is(err, artifact.ErrStorageFull):
		return "storage_full", "Недостаточно места в хранилище результатов."
	}

	if failure, ok := errors.AsType[*pipeline.NodeError](err); ok {
		safeFailure := *failure

		safeFailure.Message = "Ошибка выполнения узла отчёта."

		return safeFailure.Code, safeFailure.Error()
	}

	return "run_failed", "Не удалось выполнить отчёт."
}

// generateAndDeliver исполняет отчёт и при положительной оценке выполняет доставку.
func (o *Orchestrator) generateAndDeliver(
	ctx context.Context,
	report models.Report,
	kind models.RunKind,
	chatID *int64,
	snapshot *pipeline.Snapshot,
) (run models.Run) {
	run = models.Run{
		ID: report.RunID, ReportID: report.ID,
		ReportName: report.Name,
		Kind:       kind,
		Status:     models.RunStatusSuccess,
		ChatID:     chatID,
		StartedAt:  time.Now(),
	}

	result, err := o.generate(ctx, report, &run, snapshot)
	if ctx.Err() != nil || guard.Check(ctx) != nil {
		o.retainStopped(ctx, report, result, &run, err)

		return run
	}

	if err != nil {
		o.log.ErrorContext(ctx, "error create report", slog.Any("error", err))

		run.Status = models.RunStatusFailed
		run.ErrorCode, run.Error = reportRunError(err)

		if !isRunLimit(err) {
			o.notifyTest(ctx, kind, chatID, errText(run.ErrorCode, run.Error))
		}

		return run
	}

	if !result.Approved {
		run.Status, run.Reason = models.RunStatusSkipped, models.RunReasonEvaluate

		return run
	}

	duplicate, err := o.isDuplicate(ctx, report, result, &run)
	if err != nil {
		if ctx.Err() != nil {
			o.retainStopped(ctx, report, result, &run, nil)

			return run
		}

		o.log.ErrorContext(ctx, "compare report hash", slog.Any("error", err))

		run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "dedup_failed", "Не удалось проверить повтор отчёта."

		return run
	}

	if duplicate {
		run.Status, run.Reason = models.RunStatusSkipped, models.RunReasonDuplicate

		return run
	}

	effects := runEffects{publishedArtifacts: len(result.Files)}
	if result.Pipeline != nil {
		effects.outputErr = result.Pipeline.OutputError()
	}

	if kind == models.RunKindCron && len(report.Recipients) == 0 &&
		!hasDashboardOutput(snapshot, result.Files) {
		run.Status, run.Reason, run.DataHash = models.RunStatusSkipped, "no_recipients", ""

		return run
	}

	publishErr := o.publishArtifacts(
		ctx,
		run.ID,
		result,
	)

	if isRunLimit(publishErr) {
		failArtifactPublication(&run, publishErr)

		return run
	}

	effects.dashboardSaved, err = o.publishDashboards(ctx, run, result.Pipeline)
	effects.outputErr = errors.Join(effects.outputErr, err)

	if publishErr != nil {
		failArtifactPublication(&run, publishErr)

		if effects.dashboardSaved {
			run.Status = models.RunStatusPartial
		}

		return run
	}

	if ctx.Err() != nil {
		run.DataHash = ""

		return run
	}

	if len(report.Recipients) > 0 {
		delivered, deliveryErr := o.deliver(ctx, report, result, kind, chatID)

		effects.deliveryConfirmed = delivered > 0 || intent.Confirmed(ctx) > 0
		effects.deliveryErr = deliveryErr
	}

	run.Status = effects.status(kind, false)
	if run.Status != models.RunStatusSuccess {
		run.DataHash = ""
	}

	if run.Status == models.RunStatusInterrupted {
		run.ErrorCode, run.Error = "delivery_unknown", "Не удалось подтвердить результат доставки."

		return run
	}

	o.recordDeliveryOutcome(ctx, &run, effects)

	return run
}

func hasDashboardOutput(snapshot *pipeline.Snapshot, files []models.Data) bool {
	if snapshot != nil {
		return slices.Contains(
			dsl.ReportFormats(snapshot.DSL.Nodes),
			layout.FormatHTML,
		)
	}

	return slices.ContainsFunc(files, func(file models.Data) bool {
		return file.Format == layout.FormatHTML
	})
}

func (o *Orchestrator) recordDeliveryOutcome(
	ctx context.Context,
	run *models.Run,
	effects runEffects,
) {
	switch {
	case run.Status == models.RunStatusFailed && effects.publishedArtifacts == 0 && effects.outputErr == nil:
		run.ErrorCode, run.Error = "no_artifacts", "Выходы отчёта не сформировали артефактов."
	case effects.deliveryErr != nil:
		run.ErrorCode, run.Error = "delivery_failed", "Не удалось доставить отчёт."
		if effects.outputErr != nil {
			_, details := reportRunError(effects.outputErr)

			run.Error += "\n" + details
		}

	case effects.outputErr != nil:
		run.ErrorCode, run.Error = reportRunError(effects.outputErr)
	case run.Status == models.RunStatusFailed:
		run.ErrorCode, run.Error = "delivery_failed", "Не удалось доставить отчёт."
	}

	note := "🧪 Условие отчёта пропущено в пробном запуске"
	if run.ErrorCode != "" {
		note = errText(run.ErrorCode, run.Error)
	}

	o.notifyTest(ctx, run.Kind, run.ChatID, note)
}

func (o *Orchestrator) isDuplicate(
	ctx context.Context,
	report models.Report,
	result generator.Result,
	run *models.Run,
) (bool, error) {
	if run.Kind != models.RunKindCron && run.Kind != models.RunKindManual {
		return false, nil
	}

	run.DataHash = result.DataHash()

	if !report.Dedup {
		return false, nil
	}

	if run.DataHash == "" {
		return false, errors.New("report dataset cannot be hashed")
	}

	previous, found, err := o.runs.LastSuccessHash(ctx, report.Name)

	return found && previous == run.DataHash, err
}

// errText — текст ошибки для чата: до 500 символов (по рунам), с экранированием HTML.
func errText(code, message string) string {
	if !strings.HasPrefix(message, code+" ") {
		message = code + ": " + message
	}

	// Redact до обрезки, иначе обрезка может разрезать секрет.
	r := []rune(secret.Redact(message))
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
	if kind != models.RunKindTest || chatID == nil ||
		intent.Blocked(ctx) != nil {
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
	kind models.RunKind,
	authorChatID *int64,
) (int, error) {
	if kind == models.RunKindWeb {
		// В ответах адаптеров могут быть адрес автора или ID его личного чата.
		ctx = logger.WithoutLogs(ctx)
	}

	// Только личное письмо получает все форматы вложениями, включая HTML.
	if kind == models.RunKindWeb && len(report.Recipients) == 1 &&
		report.Recipients[0].Type == models.EmailRecipient && len(result.Files) > 0 {
		_, delivered, err := o.snd.Send(
			ctx,
			&models.Message{
				ReportName:    report.Name,
				Recipients:    report.Recipients,
				Files:         result.Files,
				PersonalEmail: true,
			},
		)

		return delivered, err
	}

	msg := models.NewMessage(
		report.Name,
		result.Files,
		deliveryMeta(result),
		report.Recipients...)
	if len(msg.Files)+len(msg.Images)+len(msg.Text) == 0 {
		return 0, errors.New("no artifacts for delivery")
	}

	msg.AuthorChatID = authorChatID

	_, delivered, sendErr := o.snd.Send(ctx, msg)
	if sendErr != nil {
		o.log.ErrorContext(
			ctx,
			"error while send message",
			slog.Any("error", sendErr),
		)
	}

	if sendErr == nil {
		o.log.InfoContext(ctx, "report generated")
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
