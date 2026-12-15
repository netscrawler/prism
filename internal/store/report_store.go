package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ReportStore хранит отчёты и их связанные данные в PostgreSQL.
type ReportStore struct {
	// pool содержит пул подключений PostgreSQL для операций хранилища.
	pool *pgxpool.Pool
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
	// log записывает события и ошибки хранилища.
	log *slog.Logger
}

// Размер страницы ниже используется для постраничной загрузки отчётов.
const (
	// ReportsPageSize ограничивает число отчётов в одной странице списка.
	ReportsPageSize = 5
)

// NewReportStore создаёт хранилище отчётов с пулом подключений и журналом.
func NewReportStore(pool *pgxpool.Pool, log *slog.Logger) *ReportStore {
	return &ReportStore{
		pool: pool,
		q:    sqlcgen.New(pool),
		log:  log.With(slog.Any("module", "store.report")),
	}
}

// Load загружает все отчёты, возвращая успешно собранные записи и объединённые ошибки остальных.
func (s *ReportStore) Load(ctx context.Context) ([]models.Report, error) {
	rows, err := s.q.ListReportRows(ctx)
	if err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}

	reports := make([]models.Report, 0, len(rows))

	var errs []error

	for _, row := range rows {
		report, err := s.assemble(ctx, row)
		if err != nil {
			s.log.ErrorContext(
				ctx,
				"error assembling report",
				slog.Any("report_name", row.Name),
				slog.Any("error", err),
			)

			errs = append(errs, fmt.Errorf("report %s: %w", row.Name, err))

			continue
		}

		reports = append(reports, *report)
	}

	return reports, errors.Join(errs...)
}

// GetByID загружает отчёт по внутреннему идентификатору.
func (s *ReportStore) GetByID(
	ctx context.Context,
	id pgtype.UUID,
) (*models.Report, error) {
	row, err := s.q.GetReportRowByID(ctx, id)
	if err != nil {
		return nil, translateNoRows(err)
	}

	return s.assemble(ctx, row)
}

// GetByName загружает отчёт по имени независимо от его активности.
func (s *ReportStore) GetByName(
	ctx context.Context,
	name string,
) (*models.Report, error) {
	row, err := s.q.GetAnyReportRowByName(ctx, name)
	if err != nil {
		return nil, translateNoRows(err)
	}

	return s.assemble(ctx, row)
}

// GetByPublicID загружает отчёт по публичному UUID и отклоняет истёкшую ссылку.
func (s *ReportStore) GetByPublicID(
	ctx context.Context,
	publicID string,
) (*models.Report, error) {
	var id pgtype.UUID

	if err := id.Scan(publicID); err != nil {
		return nil, fmt.Errorf("parse public id: %w", err)
	}

	row, err := s.q.GetReportRowByPublicLink(ctx, id)
	if err == nil {
		return s.assemble(ctx, row)
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("load public report: %w", err)
	}

	exists, err := s.q.PublicLinkExists(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("check public link: %w", err)
	}

	if exists {
		return nil, models.ErrLinkExpired
	}

	return nil, models.ErrNotFound
}

// CreatePublicLink создаёт ссылку на отчёт; ttl == 0 — бессрочная.
func (s *ReportStore) CreatePublicLink(
	ctx context.Context,
	reportName string,
	ttl time.Duration,
) (string, error) {
	var expires pgtype.Timestamptz

	if ttl > 0 {
		expires = pgtype.Timestamptz{Time: time.Now().Add(ttl), Valid: true}
	}

	id := uuid.New()

	if _, err := s.q.CreatePublicLink(ctx, sqlcgen.CreatePublicLinkParams{
		PublicID:   pgtype.UUID{Bytes: id, Valid: true},
		ReportName: reportName,
		ExpiresAt:  expires,
	}); err != nil {
		return "", fmt.Errorf("create public link: %w", translateNoRows(err))
	}

	return id.String(), nil
}

// ListPublicLinks возвращает ссылки, новые первыми; пустое reportName — без фильтра.
func (s *ReportStore) ListPublicLinks(
	ctx context.Context,
	reportName string,
) ([]models.PublicLink, error) {
	var filter *string

	if reportName != "" {
		filter = &reportName
	}

	rows, err := s.q.ListPublicLinks(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list public links: %w", err)
	}

	links := make([]models.PublicLink, 0, len(rows))
	for _, row := range rows {
		link := models.PublicLink{
			ID:        uuid.UUID(row.PublicID.Bytes).String(),
			Report:    row.ReportName,
			CreatedAt: row.CreatedAt.Time,
		}
		if row.ExpiresAt.Valid {
			link.ExpiresAt = &row.ExpiresAt.Time
		}

		links = append(links, link)
	}

	return links, nil
}

// ExpirePublicLink гасит ссылку; false, nil — ссылка уже неактивна.
func (s *ReportStore) ExpirePublicLink(
	ctx context.Context,
	publicID string,
) (bool, error) {
	var id pgtype.UUID

	if err := id.Scan(publicID); err != nil {
		return false, fmt.Errorf("parse public id: %w", err)
	}

	n, err := s.q.ExpirePublicLink(ctx, id)
	if err != nil {
		return false, fmt.Errorf("expire public link: %w", err)
	}

	if n > 0 {
		return true, nil
	}

	exists, err := s.q.PublicLinkExists(ctx, id)
	if err != nil {
		return false, fmt.Errorf("check public link: %w", err)
	}

	if !exists {
		return false, models.ErrNotFound
	}

	return false, nil
}

// LoadPaged загружает страницу отчётов, доступных учётке Telegram.
func (s *ReportStore) LoadPaged(
	ctx context.Context,
	page int,
	accountID uuid.UUID,
	privileged bool,
) ([]models.ReportForTgLK, int, error) {
	account := pgtype.UUID{Bytes: accountID, Valid: true}

	total, err := s.q.CountReportsForLK(ctx, sqlcgen.CountReportsForLKParams{
		Privileged: privileged, AccountID: account,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count reports: %w", err)
	}

	if total == 0 {
		return nil, 0, nil
	}

	page = min(max(page, 1), (int(total)+ReportsPageSize-1)/ReportsPageSize)

	rows, err := s.q.ListReportsForLK(ctx, sqlcgen.ListReportsForLKParams{
		Privileged: privileged,
		AccountID:  account,
		Limit:      ReportsPageSize,
		Offset:     int64(page-1) * ReportsPageSize,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list reports for lk: %w", err)
	}

	reports := make([]models.ReportForTgLK, 0, len(rows))
	for _, row := range rows {
		reports = append(reports, models.ReportForTgLK{
			ID:         uuid.UUID(row.ID.Bytes),
			Name:       row.Name,
			Title:      row.Title,
			Revision:   row.Revision,
			UsesPeriod: row.UsesPeriod,
		})
	}

	return reports, int(total), nil
}

// BotReportForPeriod читает DSL для показа периодов после проверки видимости.
func (s *ReportStore) BotReportForPeriod(
	ctx context.Context,
	id, accountID uuid.UUID,
	privileged, test bool,
) (sqlcgen.GetBotReportForPeriodRow, error) {
	row, err := s.q.GetBotReportForPeriod(
		ctx,
		sqlcgen.GetBotReportForPeriodParams{
			ID:         pgtype.UUID{Bytes: id, Valid: true},
			AccountID:  pgtype.UUID{Bytes: accountID, Valid: true},
			Privileged: privileged,
			Test:       test,
		},
	)

	return row, translateNoRows(err)
}

// GetLinkedCrons возвращает расписания, связанные с отчётом.
func (s *ReportStore) GetLinkedCrons(
	ctx context.Context,
	reportName string,
) ([]models.SheduleUnit, error) {
	rows, err := s.q.ListReportLinkedCrons(ctx, reportName)
	if err != nil {
		return nil, fmt.Errorf("list linked crons: %w", err)
	}

	crons := make([]models.SheduleUnit, 0, len(rows))
	for _, row := range rows {
		crons = append(
			crons,
			models.SheduleUnit{
				Crontab: derefStr(row.Cron),
				Name:    derefStr(row.Name),
			},
		)
	}

	return crons, nil
}

// assemble читает свойства DSL и привязанные общие сущности.
func (s *ReportStore) assemble(
	ctx context.Context,
	row sqlcgen.Report,
) (*models.Report, error) {
	def, err := dsl.Parse(row.Dsl)
	if err != nil {
		return nil, fmt.Errorf("read report DSL: %w", err)
	}

	recipients, err := s.q.ListRecipientsByReportID(ctx, row.ID)
	if err != nil {
		return nil, fmt.Errorf("load recipients: %w", err)
	}

	crons, err := s.q.ListCronsByReportID(ctx, row.ID)
	if err != nil {
		return nil, fmt.Errorf("load crons: %w", err)
	}

	return &models.Report{
		ID:            uuid.UUID(row.ID.Bytes),
		Revision:      row.Revision,
		Name:          row.Name,
		Title:         def.Title,
		Evaluation:    def.Evaluation,
		Active:        row.Active,
		Dedup:         def.Dedup,
		DefaultPeriod: models.PeriodName(def.DefaultPeriod),
		Recipients:    mapRecipientRows(recipients),
		Crons:         mapCronRows(crons),
		DSL:           row.Dsl,
		DSLUsesPeriod: def.UsesPeriod,
	}, nil
}

// mapRecipientRows преобразует строки получателей отчёта в элементы модели.
func mapRecipientRows(
	rows []sqlcgen.ListRecipientsByReportIDRow,
) []models.Recipient {
	recipients := make([]models.Recipient, 0, len(rows))

	for _, row := range rows {
		var chat *models.Chat

		if row.ChatID != nil {
			chat = &models.Chat{
				ChatID:      *row.ChatID,
				Title:       row.ChatTitle,
				Type:        derefStr(row.ChatType),
				Description: row.ChatDescription,
				IsActive:    derefBool(row.ChatIsActive),
				ChType:      derefStr(row.ChatChType),
			}
		}

		var email *models.EmailTemplate

		if row.EmailID != nil {
			email = &models.EmailTemplate{
				Dest:    row.Dest,
				Copy:    row.Copy,
				Subject: derefStr(row.Subject),
				Body:    row.Body,
			}
		}

		needDelete := false
		if row.NeedDeleteAfterEndOfDay != nil {
			needDelete = *row.NeedDeleteAfterEndOfDay
		}

		recipients = append(recipients, models.Recipient{
			Name:                    row.Name,
			Config:                  row.Config,
			RemotePath:              row.RemotePath,
			Chat:                    chat,
			ThreadID:                intPtr(row.ThreadID),
			Email:                   email,
			Type:                    models.RecipientType(derefStr(row.Type)),
			NeedDeleteAfterEndOfDay: needDelete,
		})
	}

	return recipients
}

// mapCronRows преобразует строки расписаний отчёта в элементы модели.
func mapCronRows(rows []sqlcgen.ListCronsByReportIDRow) []models.Cron {
	crons := make([]models.Cron, 0, len(rows))

	for _, row := range rows {
		crons = append(crons, models.Cron{
			Name:        row.Name,
			Cron:        row.Cron,
			Description: derefStr(row.Description),
			IsActive:    row.IsActive,
			EventType:   int(row.EventType),
		})
	}

	return crons
}

// derefStr возвращает значение строки по указателю или пустую строку для nil.
func derefStr(s *string) string {
	if s != nil {
		return *s
	}

	return ""
}

// derefBool возвращает значение bool по указателю или false для nil.
func derefBool(b *bool) bool {
	if b != nil {
		return *b
	}

	return false
}

// intPtr возвращает указатель на переданное целое число.
func intPtr(i *int32) *int {
	if i == nil {
		return nil
	}

	v := int(*i)

	return &v
}

// LoadQueuedRun проверяет текущее состояние отчёта и расписания перед исполнением.
func (s *ReportStore) LoadQueuedRun(
	ctx context.Context,
	run sqlcgen.Run,
) (*models.Report, error) {
	var report *models.Report

	err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		row, err := q.LockQueuedRunReport(ctx, run.ReportID)
		if err != nil {
			return translateNoRows(err)
		}

		if targetErr := checkQueuedRunTarget(
			ctx,
			q,
			run,
			row.Active,
			row.Archived,
		); targetErr != nil {
			return targetErr
		}

		tx := &ReportStore{q: q}

		report, err = tx.assemble(ctx, row)

		return err
	})

	return report, err
}

func checkQueuedRunTarget(
	ctx context.Context,
	q *sqlcgen.Queries,
	run sqlcgen.Run,
	active, archived bool,
) error {
	if archived || !active && run.Kind != string(models.RunKindTest) {
		return models.ErrNotFound
	}

	if run.Kind != string(models.RunKindCron) {
		return nil
	}

	if run.CronID == nil || run.EventType == nil {
		return models.ErrNotFound
	}

	linked, err := q.CheckCronRunTarget(ctx, sqlcgen.CheckCronRunTargetParams{
		ReportID: run.ReportID, CronID: *run.CronID, EventType: *run.EventType,
	})
	if err != nil {
		return err
	}

	if !linked {
		return models.ErrNotFound
	}

	return nil
}
