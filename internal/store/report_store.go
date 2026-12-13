package store

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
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
	id int64,
) (*models.Report, error) {
	row, err := s.q.GetReportRowByID(ctx, id)
	if err != nil {
		return nil, translateNoRows(err)
	}

	return s.assemble(ctx, sqlcgen.ListReportRowsRow(row))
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

	return s.assemble(ctx, sqlcgen.ListReportRowsRow(row))
}

// LoadByEvent загружает отчёт по имени события и при active требует активную запись.
func (s *ReportStore) LoadByEvent(
	ctx context.Context,
	event string,
	active bool,
) (*models.Report, error) {
	if active {
		row, err := s.q.GetActiveReportRowByName(ctx, event)
		if err != nil {
			return nil, translateNoRows(err)
		}

		return s.assemble(ctx, sqlcgen.ListReportRowsRow(row))
	}

	row, err := s.q.GetAnyReportRowByName(ctx, event)
	if err != nil {
		return nil, translateNoRows(err)
	}

	return s.assemble(ctx, sqlcgen.ListReportRowsRow(row))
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

	link, err := s.q.GetPublicLink(ctx, id)
	if err != nil {
		return nil, translateNoRows(err)
	}

	if link.ExpiresAt.Valid && !link.ExpiresAt.Time.After(time.Now()) {
		return nil, models.ErrLinkExpired
	}

	return s.GetByID(ctx, link.ReportID)
}

// CreatePublicLink создаёт ссылку на отчёт; ttl == 0 — бессрочная.
func (s *ReportStore) CreatePublicLink(
	ctx context.Context,
	reportName string,
	ttl time.Duration,
) (string, error) {
	row, err := s.q.GetAnyReportRowByName(ctx, reportName)
	if err != nil {
		return "", translateNoRows(err)
	}

	var expires pgtype.Timestamptz

	if ttl > 0 {
		expires = pgtype.Timestamptz{Time: time.Now().Add(ttl), Valid: true}
	}

	id := uuid.New()

	if _, err := s.q.CreatePublicLink(ctx, sqlcgen.CreatePublicLinkParams{
		PublicID:  pgtype.UUID{Bytes: id, Valid: true},
		ReportID:  int64(row.ID),
		ExpiresAt: expires,
	}); err != nil {
		return "", fmt.Errorf("create public link: %w", err)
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

	if _, err := s.q.GetPublicLink(ctx, id); err != nil {
		return false, translateNoRows(err)
	}

	return false, nil
}

// LoadPaged загружает страницу отчётов и общее число записей.
func (s *ReportStore) LoadPaged(
	ctx context.Context,
	page int,
	includeHidden bool,
) ([]models.ReportForTgLK, int, error) {
	if page <= 0 {
		page = 1
	}

	total, err := s.q.CountReportsForLK(ctx, includeHidden)
	if err != nil {
		return nil, 0, fmt.Errorf("count reports: %w", err)
	}

	if total > 0 {
		page = min(page, (int(total)+ReportsPageSize-1)/ReportsPageSize)
	}

	offset := int32(page-1) * ReportsPageSize

	rows, err := s.q.ListReportsForLK(
		ctx,
		sqlcgen.ListReportsForLKParams{
			IncludeHidden: includeHidden,
			Limit:         ReportsPageSize,
			Offset:        offset,
		},
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list reports for lk: %w", err)
	}

	reports := make([]models.ReportForTgLK, 0, len(rows))
	for _, row := range rows {
		reports = append(
			reports,
			models.ReportForTgLK{
				ID:    int(row.ID),
				Name:  row.Name,
				Title: row.Title,
			},
		)
	}

	return reports, int(total), nil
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

// Create сохраняет отчёт и его оценку, пайплайн, запросы, экспорт,
// расписания и получателей в одной транзакции. Общие связанные записи
// переиспользуются по естественным ключам.
func (s *ReportStore) Create(
	ctx context.Context,
	rep models.Report,
) (int64, error) {
	return s.createWithPool(ctx, s.pool, rep)
}

// assemble собирает модель отчёта, загружая карточки, получателей, экспорт,
// расписания и пайплайн по строке основного запроса.
func (s *ReportStore) assemble(
	ctx context.Context,
	r sqlcgen.ListReportRowsRow, // все *ReportRow*-запросы отдают одни колонки — конвертируются сюда
) (*models.Report, error) {
	cardRows, err := s.q.ListCardsByReportID(ctx, int64(r.ID))
	if err != nil {
		return nil, fmt.Errorf("load queries: %w", err)
	}

	recipientRows, err := s.q.ListRecipientsByReportID(ctx, int64(r.ID))
	if err != nil {
		return nil, fmt.Errorf("load recipients: %w", err)
	}

	exportRows, err := s.q.ListExportsByReportID(ctx, int64(r.ID))
	if err != nil {
		return nil, fmt.Errorf("load exports: %w", err)
	}

	cronRows, err := s.q.ListCronsByReportID(ctx, int64(r.ID))
	if err != nil {
		return nil, fmt.Errorf("load crons: %w", err)
	}

	var pipeline *models.Pipeline

	if r.PipelineID != nil {
		pipeData, err := s.q.GetPipelineByID(ctx, *r.PipelineID)
		if err != nil {
			return nil, translateNoRows(err)
		}

		if err := json.Unmarshal(pipeData, &pipeline); err != nil {
			return nil, fmt.Errorf("unmarshal pipeline: %w", err)
		}
	}

	return &models.Report{
		Name:          r.Name,
		Title:         r.Title,
		Queries:       mapCardRows(cardRows),
		Recipients:    mapRecipientRows(recipientRows),
		Exports:       s.mapExportRows(ctx, exportRows),
		Pipeline:      pipeline,
		Evaluation:    derefStr(r.Evaluation),
		Active:        r.Active,
		AccessFromLK:  r.AccessFromLk,
		Dedup:         r.Dedup,
		DefaultPeriod: models.PeriodName(r.DefaultPeriod),
		Crons:         mapCronRows(cronRows),
	}, nil
}

// mapCardRows преобразует строки карточек отчёта в элементы модели.
func mapCardRows(rows []sqlcgen.ListCardsByReportIDRow) []models.Card {
	cards := make([]models.Card, 0, len(rows))

	for _, row := range rows {
		cards = append(cards, models.Card{
			CardUUID:  row.CardUuid,
			Title:     row.Title,
			Type:      row.QType,
			RawParams: row.Params,
			Query:     derefStr(row.Query),
			Options:   row.Options,
			Secret:    derefStr(row.Secret),
		})
	}

	return cards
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

// mapExportRows — метод (а не свободная функция, как остальные map*Rows),
// потому что ему нужны logger и ctx для предупреждения о повреждённом
// sort_order, а свободной функции их взять неоткуда.
func (s *ReportStore) mapExportRows(
	ctx context.Context,
	rows []sqlcgen.ListExportsByReportIDRow,
) []models.Export {
	exports := make([]models.Export, 0, len(rows))

	for _, row := range rows {
		var tmpl *models.Template

		if row.TemplateID != nil {
			tmpl = &models.Template{
				ID:           int(*row.TemplateID),
				Title:        derefStr(row.TemplateTitle),
				Type:         derefStr(row.TemplateType),
				TemplateText: derefStr(row.TemplateText),
			}
		}

		var order map[string][]string

		if row.SortOrder != nil {
			if err := json.Unmarshal(row.SortOrder, &order); err != nil {
				s.log.WarnContext(
					ctx,
					"failed to unmarshal export sort_order",
					slog.Any("file_name", row.FileName),
					slog.Any("error", err),
				)
			}
		}

		exports = append(exports, models.Export{
			Format:   derefStr(row.Format),
			Template: tmpl,
			FileName: row.FileName,
			Order:    order,
		})
	}

	return exports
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

// createWithPool is Create generalized over txBeginner so tests can drive it
// against a pgxmock pool without a real *pgxpool.Pool.
func (s *ReportStore) createWithPool(
	ctx context.Context,
	pool txBeginner,
	rep models.Report,
) (int64, error) {
	var reportID int32

	err := ExecTx(ctx, pool, func(q *sqlcgen.Queries) error {
		id, err := s.createReportRow(ctx, q, rep)
		if err != nil {
			return err
		}

		reportID = id

		if err := s.linkQueries(ctx, q, reportID, rep.Queries); err != nil {
			return err
		}

		if err := s.linkExports(ctx, q, reportID, rep.Exports); err != nil {
			return err
		}

		if err := s.linkCrons(ctx, q, reportID, rep.Crons); err != nil {
			return err
		}

		return s.linkRecipients(ctx, q, reportID, rep.Recipients)
	})

	return int64(reportID), err
}

// createReportRow проверяет уникальность имени, создаёт пайплайн и evaluation
// и вставляет строку отчёта; связки с сущностями делает createWithPool.
func (s *ReportStore) createReportRow(
	ctx context.Context,
	q *sqlcgen.Queries,
	rep models.Report,
) (int32, error) {
	exists, err := q.ReportExistsByName(ctx, rep.Name)
	if err != nil {
		return 0, fmt.Errorf("check report exists: %w", err)
	}

	if exists {
		return 0, models.ErrAlreadyExist
	}

	var pipelineID *int64

	if rep.Pipeline != nil {
		id, pErr := s.createPipeline(ctx, q, rep.Pipeline)
		if pErr != nil {
			return 0, fmt.Errorf("create pipeline: %w", pErr)
		}

		pipelineID = &id
	}

	evalID, err := s.getOrCreateEvaluation(ctx, q, rep.Evaluation)
	if err != nil {
		return 0, fmt.Errorf("process evaluation: %w", err)
	}

	reportID, err := q.CreateReport(ctx, sqlcgen.CreateReportParams{
		Name:         rep.Name,
		Title:        rep.Title,
		EvalID:       evalID,
		PipelineID:   pipelineID,
		AccessFromLk: rep.AccessFromLK,
		Active:       rep.Active,
		Dedup:        rep.Dedup,
		DefaultPeriod: string(
			cmp.Or(rep.DefaultPeriod, models.PeriodToday),
		),
	})
	if err != nil {
		return 0, fmt.Errorf("create report: %w", err)
	}

	return reportID, nil
}

// linkQueries создаёт или переиспользует запросы отчёта и привязывает их к нему.
func (s *ReportStore) linkQueries(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID int32,
	queries []models.Card,
) error {
	for _, query := range queries {
		qID, err := s.getOrCreateQuery(ctx, q, query)
		if err != nil {
			return fmt.Errorf("process query %q: %w", query.Title, err)
		}

		if err := q.LinkQueryToReport(
			ctx,
			sqlcgen.LinkQueryToReportParams{
				ReportID: reportID,
				QueryID:  qID,
			},
		); err != nil {
			return fmt.Errorf("link query %d: %w", qID, err)
		}
	}

	return nil
}

// linkExports создаёт или переиспользует форматы экспорта, привязывает их
// к отчёту вместе с шаблонами.
func (s *ReportStore) linkExports(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID int32,
	exports []models.Export,
) error {
	for _, export := range exports {
		formatID, err := s.getOrCreateExportFormat(ctx, q, export.Format)
		if err != nil {
			return fmt.Errorf(
				"process export format %q: %w",
				export.Format,
				err,
			)
		}

		sortOrder, err := json.Marshal(export.Order)
		if err != nil {
			return fmt.Errorf("marshal export order: %w", err)
		}

		if err := q.LinkExportToReport(
			ctx,
			sqlcgen.LinkExportToReportParams{
				ReportID:  &reportID,
				FormatID:  &formatID,
				FileName:  export.FileName,
				SortOrder: sortOrder,
			},
		); err != nil {
			return fmt.Errorf("link export: %w", err)
		}

		if export.Template != nil {
			tmplID, err := s.getOrCreateTemplate(ctx, q, *export.Template)
			if err != nil {
				return fmt.Errorf(
					"process template %q: %w",
					export.Template.Title,
					err,
				)
			}

			if err := q.LinkTemplateToReport(
				ctx,
				sqlcgen.LinkTemplateToReportParams{
					ReportID:   reportID,
					TemplateID: tmplID,
				},
			); err != nil {
				return fmt.Errorf("link template: %w", err)
			}
		}
	}

	return nil
}

// linkCrons создаёт или переиспользует кроны отчёта и привязывает их к нему.
func (s *ReportStore) linkCrons(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID int32,
	crons []models.Cron,
) error {
	for _, cron := range crons {
		cID, err := s.getOrCreateCron(ctx, q, cron)
		if err != nil {
			return fmt.Errorf("process cron %q: %w", cron.Name, err)
		}

		if err := q.LinkCronToReport(
			ctx,
			sqlcgen.LinkCronToReportParams{ReportID: reportID, CronID: cID},
		); err != nil {
			return fmt.Errorf("link cron %d: %w", cID, err)
		}
	}

	return nil
}

// linkRecipients создаёт или переиспользует получателей отчёта и привязывает
// их к нему.
func (s *ReportStore) linkRecipients(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID int32,
	recipients []models.Recipient,
) error {
	for _, recipient := range recipients {
		rID, err := s.getOrCreateRecipient(ctx, q, recipient)
		if err != nil {
			return fmt.Errorf(
				"process recipient %q: %w",
				recipient.Name,
				err,
			)
		}

		if err := q.LinkRecipientToReport(
			ctx,
			sqlcgen.LinkRecipientToReportParams{
				ReportID:    &reportID,
				RecipientID: &rID,
			},
		); err != nil {
			return fmt.Errorf("link recipient %d: %w", rID, err)
		}
	}

	return nil
}

// getOrCreateEvaluation возвращает существующую оценку или создаёт её для отчёта.
func (s *ReportStore) getOrCreateEvaluation(
	ctx context.Context,
	q *sqlcgen.Queries,
	eval string,
) (int64, error) {
	id, err := q.FindEvaluationIDByExpr(ctx, eval)
	if err == nil {
		return int64(id), nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, fmt.Errorf("find evaluation: %w", err)
	}

	id, err = q.CreateEvaluation(ctx, eval)

	return int64(id), err
}

// createPipeline создаёт последовательность шагов обработки отчёта.
func (s *ReportStore) createPipeline(
	ctx context.Context,
	q *sqlcgen.Queries,
	pipe *models.Pipeline,
) (int64, error) {
	pipeBytes, err := json.Marshal(pipe)
	if err != nil {
		return 0, fmt.Errorf("marshal pipeline: %w", err)
	}

	id, err := q.CreatePipeline(ctx, pipeBytes)

	return int64(id), err
}

// getOrCreateQuery возвращает существующий запрос источника данных или создаёт новый.
func (s *ReportStore) getOrCreateQuery(
	ctx context.Context,
	q *sqlcgen.Queries,
	card models.Card,
) (int32, error) {
	// Пустой query хранится как NULL (старые типы mb/jira/appmetrica).
	var query *string

	if card.Query != "" {
		query = &card.Query
	}

	options := []byte("{}")
	if len(card.Options) > 0 {
		options = card.Options
	}

	var secret *string

	if card.Secret != "" {
		secret = &card.Secret
	}

	id, err := q.FindQueryIDByUUIDAndTitle(
		ctx,
		sqlcgen.FindQueryIDByUUIDAndTitleParams{
			CardUuid: card.CardUUID, Title: card.Title, Query: query,
			Options: options, Secret: secret,
		},
	)
	if err == nil {
		return id, nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, fmt.Errorf("find query: %w", err)
	}

	// card.RawParams заполняется только при чтении карточки из БД (тег json:"-"
	// исключает его из JSON-декодирования). Путь создания отчёта
	// (ReportManager.Create -> json.Decoder) заполняет только card.Params,
	// поэтому RawParams здесь всегда nil — раньше это приводило к тому, что
	// реальные параметры карточки молча терялись и записывались как "{}".
	var params []byte

	switch {
	case len(card.RawParams) > 0:
		params = card.RawParams
	case len(card.Params) > 0:
		params, err = json.Marshal(card.Params)
		if err != nil {
			return 0, fmt.Errorf("marshal card params: %w", err)
		}

	default:
		params = []byte("{}")
	}

	id, err = q.CreateQuery(ctx, sqlcgen.CreateQueryParams{
		CardUuid: card.CardUUID,
		Title:    card.Title,
		QType:    card.Type,
		Params:   params,
		Query:    query,
		Options:  options,
		Secret:   secret,
	})

	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) && pgErr.Code == "23503" &&
		pgErr.ConstraintName == "queries_secret_fkey" {
		return 0, fmt.Errorf("secret %q not found", card.Secret)
	}

	return id, err
}

// getOrCreateExportFormat возвращает существующий формат экспорта или создаёт его.
func (s *ReportStore) getOrCreateExportFormat(
	ctx context.Context,
	q *sqlcgen.Queries,
	format string,
) (int32, error) {
	id, err := q.FindExportFormatIDByFormat(ctx, &format)
	if err == nil {
		return id, nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, fmt.Errorf("find export format: %w", err)
	}

	return q.CreateExportFormat(ctx, &format)
}

// getOrCreateTemplate возвращает существующий шаблон или создаёт его.
func (s *ReportStore) getOrCreateTemplate(
	ctx context.Context,
	q *sqlcgen.Queries,
	tmpl models.Template,
) (int32, error) {
	id, err := q.FindTemplateIDByTitleAndType(
		ctx,
		sqlcgen.FindTemplateIDByTitleAndTypeParams{
			Title: &tmpl.Title, Type: tmpl.Type,
		},
	)
	if err == nil {
		return id, nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, fmt.Errorf("find template: %w", err)
	}

	return q.CreateTemplate(ctx, sqlcgen.CreateTemplateParams{
		TemplateText: &tmpl.TemplateText, Title: &tmpl.Title, Type: tmpl.Type,
	})
}

// getOrCreateCron возвращает существующее расписание или создаёт его.
func (s *ReportStore) getOrCreateCron(
	ctx context.Context,
	q *sqlcgen.Queries,
	cron models.Cron,
) (int32, error) {
	id, err := q.FindCronIDByNameAndExpr(
		ctx,
		sqlcgen.FindCronIDByNameAndExprParams{
			Name: cron.Name, Cron: cron.Cron,
		},
	)
	if err == nil {
		return id, nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, fmt.Errorf("find cron: %w", err)
	}

	eventType, err := checkedInt32(cron.EventType)
	if err != nil {
		return 0, fmt.Errorf("cron event type: %w", err)
	}

	return q.CreateCron(ctx, sqlcgen.CreateCronParams{
		Cron: cron.Cron, Name: cron.Name, Description: &cron.Description,
		IsActive: cron.IsActive, EventType: eventType,
	})
}

// getOrCreateRecipient возвращает существующего получателя или создаёт его.
func (s *ReportStore) getOrCreateRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipient models.Recipient,
) (int32, error) {
	id, err := q.FindRecipientIDByName(ctx, recipient.Name)
	if err == nil {
		return id, nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, fmt.Errorf("find recipient: %w", err)
	}

	return s.createRecipient(ctx, q, recipient)
}

// createRecipient создаёт получателя отчёта и его настройки доставки.
func (s *ReportStore) createRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	recipient models.Recipient,
) (int32, error) {
	var chatID, emailID *int32

	if recipient.Chat != nil {
		id, err := s.getOrCreateChat(ctx, q, *recipient.Chat)
		if err != nil {
			return 0, err
		}

		chatID = &id
	}

	if recipient.Email != nil {
		id, err := q.CreateEmailTemplate(ctx, sqlcgen.CreateEmailTemplateParams{
			Dest: recipient.Email.Dest, Copy: recipient.Email.Copy,
			Subject: recipient.Email.Subject, Body: recipient.Email.Body,
		})
		if err != nil {
			return 0, err
		}

		emailID = &id
	}

	var threadID *int32

	if recipient.ThreadID != nil {
		v, err := checkedInt32(*recipient.ThreadID)
		if err != nil {
			return 0, fmt.Errorf("recipient thread ID: %w", err)
		}

		threadID = &v
	}

	recipientType := string(recipient.Type)

	return q.CreateRecipient(ctx, sqlcgen.CreateRecipientParams{
		Name: recipient.Name, RemotePath: recipient.RemotePath, ChatID: chatID,
		ThreadID: threadID, EmailID: emailID, Type: &recipientType,
		NeedDeleteAfterEndOfDay: &recipient.NeedDeleteAfterEndOfDay,
	})
}

// getOrCreateChat возвращает существующий чат или создаёт его.
func (s *ReportStore) getOrCreateChat(
	ctx context.Context,
	q *sqlcgen.Queries,
	chat models.Chat,
) (int32, error) {
	id, err := q.FindChatIDByChatID(ctx, chat.ChatID)
	if err == nil {
		return id, nil
	}

	if translated := translateNoRows(
		err,
	); !errors.Is(
		translated,
		models.ErrNotFound,
	) {
		return 0, err
	}

	return q.CreateChat(ctx, sqlcgen.CreateChatParams{
		ChatID:      chat.ChatID,
		Title:       chat.Title,
		Type:        chat.Type,
		Description: chat.Description,
		IsActive:    chat.IsActive,
		ChType:      chat.ChType,
	})
}
