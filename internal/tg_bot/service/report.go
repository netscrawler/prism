package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/dsl"
	eventcreator "support_bot/internal/event_creator"
	"support_bot/internal/models"
	"support_bot/internal/params"
	"support_bot/internal/sheduler"
	"support_bot/internal/store"

	"github.com/robfig/cron/v3"
)

// ErrReportRequiresRequest означает, что боту недоступен ввод обязательных параметров.
var ErrReportRequiresRequest = errors.New("report requires request parameters")

// ReportProvider задаёт операции чтения отчётов для Telegram-сервиса.
type ReportProvider interface {
	// GetByName загружает отчёт по имени.
	GetByName(ctx context.Context, reportName string) (*models.Report, error)
	// LoadPaged возвращает страницу отчётов и общее число записей.
	LoadPaged(
		ctx context.Context,
		page int,
		includeHidden bool,
	) ([]models.ReportForTgLK, int, error)
	// GetLinkedCrons возвращает расписания, связанные с отчётом.
	GetLinkedCrons(
		ctx context.Context,
		reportName string,
	) ([]models.SheduleUnit, error)
}

// RunLister отдаёт журнал запусков отчёта (новые сначала).
type RunLister interface {
	// List возвращает последние запуски отчёта в заданном количестве.
	List(
		ctx context.Context,
		reportName string,
		limit int,
	) ([]models.Run, error)
}

// Report запускает отчёты и готовит сведения о них для Telegram.
type Report struct {
	// EventAPI ставит события генерации отчётов в очередь.
	*eventcreator.EventAPI

	// schedule передаёт команды планировщику.
	schedule *sheduler.SheduleAPI
	// repo загружает отчёты и их расписания из хранилища.
	repo ReportProvider
	// lookup повторно проверяет права перед переключением планировщика.
	lookup auth.TelegramPrincipalLookup
	// runs читает историю запусков отчётов.
	runs RunLister

	// log записывает события и ошибки Telegram-сервиса.
	log *slog.Logger
}

// NewReportService создаёт Telegram-сервис отчётов с очередями и хранилищами.
func NewReportService(
	shd *sheduler.SheduleAPI,
	eventAPI *eventcreator.EventAPI,
	repo ReportProvider,
	runs RunLister,
	lookup auth.TelegramPrincipalLookup,
	log *slog.Logger,
) *Report {
	l := log.With(slog.Any("module", "tg_bot.service.report"))

	return &Report{
		schedule: shd,
		lookup:   lookup,
		EventAPI: eventAPI,
		repo:     repo,
		runs:     runs,
		log:      l,
	}
}

// ListRuns возвращает последние запуски отчёта с заданным ограничением числа записей.
func (r *Report) ListRuns(
	ctx context.Context,
	reportName string,
	limit int,
) ([]models.Run, error) {
	return r.runs.List(ctx, reportName, limit)
}

// LoadReportsWithPagination загружает первую страницу отчётов и число страниц.
func (r *Report) LoadReportsWithPagination(
	ctx context.Context,
) (models.LoadReportRPL, error) {
	return r.LoadReportByPage(ctx, 1)
}

// LoadReportByPage загружает указанную страницу отчётов.
func (r *Report) LoadReportByPage(
	ctx context.Context,
	page int,
) (models.LoadReportRPL, error) {
	p, _ := auth.PrincipalFrom(ctx)

	reports, rCount, err := r.repo.LoadPaged(ctx, page, auth.IsEditorOrAdmin(p))
	if err != nil {
		return models.LoadReportRPL{}, err
	}

	if rCount <= 0 {
		return models.LoadReportRPL{}, errors.New("reports not found")
	}

	pageCount := (rCount + store.ReportsPageSize - 1) / store.ReportsPageSize

	page = min(max(page, 1), pageCount)

	rpl := models.LoadReportRPL{
		ReportsTotal: rCount,
		PageCount:    pageCount,
		CurrentPage:  page,
		Reports:      reports,
	}

	return rpl, nil
}

// GenerateReportByName ставит разовую генерацию отчёта для указанного чата в очередь.
func (r *Report) GenerateReportByName(
	ctx context.Context,
	reportName string,
	chat *models.Chat,
	period models.PeriodName,
) error {
	if _, err := r.loadRunnableReport(ctx, reportName); err != nil {
		return err
	}

	r.ProduceSpecialEvent(ctx, reportName, tgRecipient(chat), period)

	return nil
}

// GenerateTestReportByName — пробный запуск отчёта админом в его чат.
func (r *Report) GenerateTestReportByName(
	ctx context.Context,
	reportName string,
	chat *models.Chat,
	period models.PeriodName,
) error {
	if _, err := r.loadRunnableReport(ctx, reportName); err != nil {
		return err
	}

	r.ProduceTestEvent(ctx, reportName, tgRecipient(chat), period)

	return nil
}

// UsesPeriod проверяет доступность запуска из бота и необходимость выбора периода.
func (r *Report) UsesPeriod(
	ctx context.Context,
	reportName string,
) (bool, error) {
	rpt, err := r.loadRunnableReport(ctx, reportName)
	if err != nil {
		return false, err
	}

	return rpt.UsesPeriod(), nil
}

func (r *Report) loadRunnableReport(
	ctx context.Context,
	reportName string,
) (*models.Report, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, auth.ErrInvalidCredentials
	}

	if !auth.IsEditorOrAdmin(p) {
		return nil, models.ErrNotFound
	}

	report, err := r.repo.GetByName(ctx, reportName)
	if err != nil || len(report.DSL) == 0 {
		return report, err
	}

	definition, err := dsl.Parse(report.DSL)
	if err != nil {
		return nil, err
	}

	if params.RequiresRequest(definition.Parameters) {
		return nil, ErrReportRequiresRequest
	}

	return report, nil
}

// SetCronRunning проверяет текущее право и переключает планировщик.
func (r *Report) SetCronRunning(
	ctx context.Context,
	telegramID int64,
	running bool,
) error {
	if err := authorizeDelivery(ctx, r.lookup, telegramID); err != nil {
		return err
	}

	if running {
		r.schedule.Start()
	} else {
		r.schedule.Stop()
	}

	return nil
}

// tgRecipient создаёт получателя разового отчёта для текущего Telegram-чата.
func tgRecipient(chat *models.Chat) models.Recipient {
	return models.Recipient{
		Name:                    "SpetialTGRcpt",
		Chat:                    chat,
		Type:                    models.TelegramRecipient,
		NeedDeleteAfterEndOfDay: false,
	}
}

// GenerateAndSendReportByName ставит генерацию и рассылку отчёта в очередь.
func (r *Report) GenerateAndSendReportByName(
	ctx context.Context,
	reportName string,
) error {
	if _, err := r.loadRunnableReport(ctx, reportName); err != nil {
		return err
	}

	r.ProduceGenEvent(ctx, reportName)

	return nil
}

// GetReportInfoByName собирает описание отчёта, источников, получателей и расписаний.
func (r *Report) GetReportInfoByName(
	ctx context.Context,
	reportName string,
) (models.ReportInfo, error) {
	rpt, err := r.repo.GetByName(ctx, reportName)
	if err != nil {
		return models.ReportInfo{}, fmt.Errorf(
			"%w: (%w)",
			models.ErrInternal,
			err,
		)
	}

	var cronString, recipientString []string

	crons, err := r.repo.GetLinkedCrons(ctx, reportName)
	if err != nil {
		cronString = []string{
			fmt.Sprintf("%s: (%s)", models.ErrInternal.Error(), err.Error()),
		}
	}

	for _, cron := range crons {
		cronString = append(cronString, cron.String())
	}

	for _, rcpt := range rpt.Recipients {
		recipientString = append(recipientString, rcpt.String())
	}

	nextCronStr := ""

	if len(cronString) > 0 {
		nextCron, err := calculateNearestCronActivation(crons)
		if err != nil {
			nextCronStr = err.Error()
		} else {
			nextCronStr = nextCron.String()
		}
	}

	rpInf := models.ReportInfo{
		Name:       rpt.Name,
		Title:      rpt.Title,
		Evaluation: rpt.Evaluation,
		Recipients: recipientString,
		LinkedCron: cronString,
		NextCron:   nextCronStr,
	}

	return rpInf, nil
}

// calculateNearestCronActivation находит ближайшее следующее срабатывание среди расписаний.
func calculateNearestCronActivation(
	units []models.SheduleUnit,
) (time.Time, error) {
	var nearest time.Time

	for _, u := range units {
		t, err := calculateNextCronActivation(u.Crontab)
		if err != nil {
			continue
		}

		if nearest.IsZero() || t.Before(nearest) {
			nearest = t
		}
	}

	if nearest.IsZero() {
		return time.Time{}, errors.New("error calculating next cron activation")
	}

	return nearest, nil
}

// calculateNextCronActivation вычисляет следующее срабатывание cron-выражения.
func calculateNextCronActivation(cronTab string) (time.Time, error) {
	cr, err := cron.ParseStandard(cronTab)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: (%w)", models.ErrInternal, err)
	}

	return cr.Next(time.Now()), nil
}
