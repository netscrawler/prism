package service

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrReportRequiresRequest означает, что боту недоступен ввод обязательных параметров.
var ErrReportRequiresRequest = store.ErrRunRequiresParameters

// ReportProvider задаёт операции чтения отчётов для Telegram-сервиса.
type ReportProvider interface {
	GetByID(context.Context, pgtype.UUID) (*models.Report, error)
	LoadPaged(
		context.Context,
		int,
		uuid.UUID,
		bool,
	) ([]models.BotReport, int, error)
	BotReportForPeriod(
		context.Context,
		uuid.UUID,
		uuid.UUID,
		bool,
		bool,
	) (sqlcgen.GetBotReportForPeriodRow, error)
	GetLinkedCrons(context.Context, string) ([]models.SheduleUnit, error)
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

// BotRunAdmission записывает запрос бота в долговечную очередь.
type BotRunAdmission interface {
	EnqueueBot(
		context.Context,
		string,
		runqueue.RunRequest,
		int64,
	) (uuid.UUID, error)
}

// Report запускает отчёты и готовит сведения о них для Telegram.
type Report struct {
	// admission ставит запуски отчётов в очередь.
	admission BotRunAdmission

	// repo загружает отчёты и их расписания из хранилища.
	repo ReportProvider
	// runs читает историю запусков отчётов.
	runs RunLister
	// location задаёт часовой пояс расписаний.
	location *time.Location

	// log записывает события и ошибки Telegram-сервиса.
	log *slog.Logger
}

// NewReportService создаёт Telegram-сервис отчётов с очередями и хранилищами.
func NewReportService(
	admission BotRunAdmission,
	repo ReportProvider,
	runs RunLister,
	log *slog.Logger,
	location *time.Location,
) *Report {
	l := log.With(slog.Any("module", "tg_bot.service.report"))

	return &Report{
		admission: admission,
		repo:      repo,
		runs:      runs,
		location:  location,
		log:       l,
	}
}

// ListRuns возвращает последние запуски отчёта с заданным ограничением числа записей.
func (r *Report) ListRuns(
	ctx context.Context,
	id uuid.UUID,
	limit int,
) (string, []models.Run, error) {
	report, err := r.repo.GetByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		return "", nil, err
	}

	if len(report.DSL) == 0 {
		return "", nil, models.ErrNotFound
	}

	runs, err := r.runs.List(ctx, report.Name, limit)

	return report.Name, runs, err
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
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return models.LoadReportRPL{}, auth.ErrInvalidCredentials
	}

	reports, rCount, err := r.repo.LoadPaged(
		ctx,
		page,
		p.AccountID,
		auth.IsEditorOrAdmin(p),
	)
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

// Enqueue принимает запрос Telegram и возвращает ошибку, если он не был принят.
func (r *Report) Enqueue(
	ctx context.Context,
	key string,
	request runqueue.RunRequest,
	telegramID int64,
) error {
	_, err := r.admission.EnqueueBot(ctx, key, request, telegramID)

	return err
}

// CheckPeriodChoice проверяет доступ и ревизию перед показом периодов.
func (r *Report) CheckPeriodChoice(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	test bool,
) error {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return auth.ErrInvalidCredentials
	}

	privileged := auth.IsEditorOrAdmin(p)
	if test && !privileged {
		return auth.ErrPermissionDenied
	}

	row, err := r.repo.BotReportForPeriod(
		ctx,
		id,
		p.AccountID,
		privileged,
		test,
	)
	if err != nil {
		return err
	}

	if row.Revision != revision {
		return &models.VersionConflictError{Current: row.Revision}
	}

	definition, err := dsl.Parse(row.Dsl)
	if err != nil {
		return fmt.Errorf("read report DSL: %w", err)
	}

	if !definition.UsesPeriod {
		return models.ErrNotFound
	}

	if params.RequiresRequest(definition.Parameters) {
		return ErrReportRequiresRequest
	}

	return nil
}

// GetReportInfo собирает описание отчёта, источников, получателей и расписаний.
func (r *Report) GetReportInfo(
	ctx context.Context,
	id uuid.UUID,
) (models.ReportInfo, error) {
	rpt, err := r.repo.GetByID(ctx, pgtype.UUID{Bytes: id, Valid: true})
	if err != nil {
		return models.ReportInfo{}, fmt.Errorf(
			"%w: (%w)",
			models.ErrInternal,
			err,
		)
	}

	if len(rpt.DSL) == 0 {
		return models.ReportInfo{
			Restricted: true,
			ID:         rpt.ID,
			Revision:   rpt.Revision,
			UsesPeriod: rpt.UsesPeriod(),
			Name:       rpt.Name,
			Title:      rpt.Title,
		}, nil
	}

	var cronString, recipientString []string

	crons, err := r.repo.GetLinkedCrons(ctx, rpt.Name)
	if err != nil {
		cronString = []string{
			fmt.Sprintf("%s: (%s)", models.ErrInternal.Error(), err.Error()),
		}
	}

	var visible []models.SheduleUnit

	for _, cron := range crons {
		if cron.Crontab == "" {
			cronString = append(cronString, html.EscapeString(cron.Name))

			continue
		}

		visible = append(visible, cron)
		cronString = append(cronString, cron.String())
	}

	for _, rcpt := range rpt.Recipients {
		if rcpt.Chat == nil && rcpt.Email == nil && rcpt.RemotePath == nil {
			recipientString = append(
				recipientString,
				html.EscapeString(fmt.Sprintf("%s (%s)", rcpt.Name, rcpt.Type)),
			)

			continue
		}

		recipientString = append(recipientString, rcpt.String())
	}

	nextCronStr := ""

	if len(visible) > 0 {
		nextCron, err := calculateNearestCronActivation(
			visible,
			time.Now().In(r.location),
		)
		if err != nil {
			nextCronStr = err.Error()
		} else {
			nextCronStr = nextCron.String()
		}
	}

	rpInf := models.ReportInfo{
		ID:         rpt.ID,
		Revision:   rpt.Revision,
		UsesPeriod: rpt.UsesPeriod(),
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
	now time.Time,
) (time.Time, error) {
	var nearest time.Time

	for _, u := range units {
		schedule, err := models.ParseCron(u.Crontab)
		if err != nil {
			continue
		}

		next := schedule.Next(now)
		if !next.IsZero() && (nearest.IsZero() || next.Before(nearest)) {
			nearest = next
		}
	}

	if nearest.IsZero() {
		return time.Time{}, errors.New("error calculating next cron activation")
	}

	return nearest, nil
}
