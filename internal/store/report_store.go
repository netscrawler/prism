package store

import (
	"context"
	"fmt"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ReportStore хранит отчёты и их связанные данные в PostgreSQL.
type ReportStore struct {
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
}

// Размер страницы ниже используется для постраничной загрузки отчётов.
const (
	// ReportsPageSize ограничивает число отчётов в одной странице списка.
	ReportsPageSize = 5
)

// NewReportStore создаёт хранилище для чтения отчётов из PostgreSQL.
func NewReportStore(db sqlcgen.DBTX) *ReportStore {
	return &ReportStore{q: sqlcgen.New(db)}
}

// GetByID читает карточку бота. Без прав на описание доступны только поля запуска.
func (s *ReportStore) GetByID(
	ctx context.Context,
	id pgtype.UUID,
) (*models.Report, error) {
	actor, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, auth.ErrInvalidCredentials
	}

	row, err := s.q.GetBotReport(
		ctx,
		sqlcgen.GetBotReportParams{
			ID:        id,
			AccountID: pgtype.UUID{Bytes: actor.AccountID, Valid: true},
		},
	)
	if err != nil {
		return nil, translateNoRows(err)
	}

	if row.FullAccess {
		return s.assemble(
			ctx,
			row.Report,
			pgtype.UUID{Bytes: actor.AccountID, Valid: true},
		)
	}

	def, err := dsl.Parse(row.Report.Dsl)
	if err != nil {
		return nil, fmt.Errorf("read bot report: %w", err)
	}

	return &models.Report{
		ID:            id.Bytes,
		Name:          row.Report.Name,
		Title:         def.Title,
		Revision:      row.Report.Revision,
		DSLUsesPeriod: def.UsesPeriod,
		Active:        row.Report.Active,
	}, nil
}

// LoadPaged загружает страницу отчётов, доступных учётке Telegram.
func (s *ReportStore) LoadPaged(
	ctx context.Context,
	page int,
	accountID uuid.UUID,
	privileged bool,
) ([]models.BotReport, int, error) {
	account := pgtype.UUID{Bytes: accountID, Valid: true}

	total, err := s.q.CountBotReports(ctx, sqlcgen.CountBotReportsParams{
		Privileged: privileged, AccountID: account,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count reports: %w", err)
	}

	if total == 0 {
		return nil, 0, nil
	}

	page = min(max(page, 1), (int(total)+ReportsPageSize-1)/ReportsPageSize)

	rows, err := s.q.ListBotReports(ctx, sqlcgen.ListBotReportsParams{
		Privileged: privileged,
		AccountID:  account,
		Limit:      ReportsPageSize,
		Offset:     int64(page-1) * ReportsPageSize,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list bot reports: %w", err)
	}

	reports := make([]models.BotReport, 0, len(rows))
	for _, row := range rows {
		reports = append(reports, models.BotReport{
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
	actor, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, auth.ErrInvalidCredentials
	}

	rows, err := s.q.ListReportLinkedCrons(
		ctx,
		sqlcgen.ListReportLinkedCronsParams{
			Actor: pgtype.UUID{Bytes: actor.AccountID, Valid: true},
			Name:  reportName,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list linked crons: %w", err)
	}

	crons := make([]models.SheduleUnit, 0, len(rows))
	for _, row := range rows {
		if !row.Visible {
			row.Cron = nil
		}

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

// assemble читает свойства DSL и получателей отчёта.
func (s *ReportStore) assemble(
	ctx context.Context,
	row sqlcgen.Report,
	botActor pgtype.UUID,
) (*models.Report, error) {
	def, err := dsl.Parse(row.Dsl)
	if err != nil {
		return nil, fmt.Errorf("read report DSL: %w", err)
	}

	recipients, err := s.q.ListRecipientsByReportID(
		ctx,
		sqlcgen.ListRecipientsByReportIDParams{
			ReportID: row.ID,
			BotActor: botActor,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("load recipients: %w", err)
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
		if row.HideRecipient || (row.ChatEntityID != nil && row.HideChat) {
			recipients = append(
				recipients,
				models.Recipient{
					Name: row.Name,
					Type: models.RecipientType(derefStr(row.Type)),
				},
			)

			continue
		}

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
