package service

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"log/slog"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/browser"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	dashboardObject          = "dashboard"
	dashboardDraftAction     = "dashboard.draft"
	dashboardAccessAction    = "dashboard.access"
	dashboardArchiveAction   = "dashboard.archive"
	dashboardPublishAction   = "dashboard.publish"
	dashboardRollbackAction  = "dashboard.rollback"
	dashboardDuplicateAction = "dashboard.duplicate"
)

// DashboardManager управляет самостоятельными дашбордами кабинета.
type DashboardManager struct {
	datasets *DatasetManager
	browser  *browser.Pool
	pool     *pgxpool.Pool
	q        *sqlcgen.Queries
	log      *slog.Logger
}

// NewDashboardManager создаёт сервис каталога дашбордов.
func NewDashboardManager(
	pool *pgxpool.Pool,
	log *slog.Logger,
	datasets *DatasetManager,
	chromium *browser.Pool,
) *DashboardManager {
	return &DashboardManager{
		pool:     pool,
		q:        sqlcgen.New(pool),
		log:      log,
		datasets: datasets,
		browser:  chromium,
	}
}

// DashboardItem содержит только открытые читателю метаданные.
type DashboardItem struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Level       string    `json:"level"`
	Revision    int64     `json:"-"`
}

// DashboardDraft хранит полный документ без потери точности чисел в запросах.
type DashboardDraft struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Definition  jsontext.Value `json:"definition"`
}

func (d DashboardDraft) validateAndReplaceSources(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	previous []byte,
	keepPublished bool,
) error {
	if err := checkCatalogName(
		d.Name,
		d.Description,
		"Проверьте название и описание дашборда.",
	); err != nil {
		return err
	}

	doc, result := dsl.ValidateDashboard(d.Definition, dsl.ValidationContext{})
	if !result.Valid {
		issue := result.Fields[0]

		return &auth.ValidationError{
			Field:   catalogDefinitionField + issue.Path,
			Code:    issue.Code,
			Message: issue.Message,
		}
	}

	if err := checkLibraryLinks(ctx, q, doc.Panels, previous); err != nil {
		return err
	}

	var retained [][]dsl.Node

	if keepPublished {
		published, err := publishedDashboardGraphs(ctx, q, id)
		if err != nil {
			return err
		}

		retained = published
	}

	return replaceDashboardSources(ctx, q, id, dashboardGraphs(doc), retained)
}

// List возвращает страницу видимых дашбордов и их общее число.
func (m *DashboardManager) List(
	ctx context.Context,
	limit, offset int,
	published bool,
) ([]DashboardItem, int, error) {
	row, err := m.q.ListDashboards(
		ctx,
		sqlcgen.ListDashboardsParams{
			Actor:      accessActor(ctx),
			Published:  published,
			PageSize:   int64(limit),
			PageOffset: int64(offset),
		},
	)
	if err != nil {
		return nil, 0, err
	}

	var items []DashboardItem

	if err := json.Unmarshal(row.Items, &items); err != nil {
		return nil, 0, err
	}

	return items, int(row.Total), nil
}

func readDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	draft bool,
) (sqlcgen.GetDashboardRow, error) {
	row, err := q.GetDashboard(
		ctx,
		sqlcgen.GetDashboardParams{
			ID:        accessUUID(id),
			Actor:     accessActor(ctx),
			WithDraft: draft,
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, models.ErrNotFound
	}

	if err == nil && draft && row.Draft == nil {
		return row, auth.ErrPermissionDenied
	}

	return row, err
}

// Get открывает карточку по постоянному идентификатору.
func (m *DashboardManager) Get(
	ctx context.Context,
	id uuid.UUID,
) (DashboardItem, error) {
	row, err := readDashboard(ctx, m.q, id, false)
	if err != nil {
		return DashboardItem{}, err
	}

	return DashboardItem{
		ID:          id,
		Name:        row.Name,
		Description: row.Description,
		Level:       row.Level,
		Revision:    row.Revision,
	}, nil
}

// Draft возвращает редактору документ и ревизию.
func (m *DashboardManager) Draft(
	ctx context.Context,
	id uuid.UUID,
) (DashboardDraft, int64, error) {
	row, err := readDashboard(ctx, m.q, id, true)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return DashboardDraft{}, 0, m.AuditDenied(ctx, dashboardDraftAction)
	}

	if err != nil {
		return DashboardDraft{}, 0, err
	}

	return DashboardDraft{
		Name:        row.Name,
		Description: row.Description,
		Definition:  row.Draft,
	}, row.Revision, nil
}

// GetAccess возвращает назначения только управляющему.
func (m *DashboardManager) GetAccess(
	ctx context.Context,
	id uuid.UUID,
) (DatasetAccess, error) {
	row, err := m.q.GetDashboardAccess(
		ctx,
		sqlcgen.GetDashboardAccessParams{
			Actor: accessActor(ctx),
			ID:    accessUUID(id),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DatasetAccess{}, models.ErrNotFound
	}

	if err != nil {
		return DatasetAccess{}, err
	}

	if row.Level != "manage" {
		return DatasetAccess{}, m.AuditDenied(ctx, dashboardAccessAction)
	}

	access := DatasetAccess{Revision: row.Revision}
	if err := json.Unmarshal(row.Assignments, &access); err != nil {
		return DatasetAccess{}, err
	}

	return access, nil
}

// AuditDenied фиксирует отказ без содержимого документа.
func (m *DashboardManager) AuditDenied(
	ctx context.Context,
	action string,
) error {
	return catalogDenied(ctx, m.pool, m.log, dashboardObject, action)
}

func (m *DashboardManager) write(
	ctx context.Context,
	id uuid.UUID,
	action string,
	write func(*sqlcgen.Queries) error,
) error {
	event := audit.Event{
		ObjectType: dashboardObject,
		ObjectKey:  id.String(),
		Action:     action,
	}

	return writeCatalog(ctx, m.pool, m.log, auth.PermReportsWrite, event, write)
}

// CreateDraft сохраняет личный дашборд автора.
func (m *DashboardManager) CreateDraft(
	ctx context.Context,
	input DashboardDraft,
) (uuid.UUID, error) {
	id := uuid.New()

	err := m.write(ctx, id, "dashboard.create", func(q *sqlcgen.Queries) error {
		return input.create(ctx, q, id, nil)
	})
	if err != nil {
		return uuid.Nil, err
	}

	return id, nil
}

func (d DashboardDraft) create(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	previous []byte,
) error {
	if err := d.validateAndReplaceSources(
		ctx,
		q,
		id,
		previous,
		false,
	); err != nil {
		return err
	}

	return q.CreateDashboard(ctx, sqlcgen.CreateDashboardParams{
		ID:          accessUUID(id),
		OwnerID:     accessActor(ctx),
		Name:        d.Name,
		Description: d.Description,
		Draft:       d.Definition,
	})
}

func canWriteDashboard(level, action string) bool {
	if level == string(sqlcgen.DashboardLevelManage) {
		return true
	}

	publish := level == string(sqlcgen.DashboardLevelPublish)
	switch action {
	case dashboardDraftAction, dashboardDuplicateAction:
		return publish || level == string(sqlcgen.DashboardLevelEdit)
	case dashboardPublishAction, dashboardRollbackAction:
		return publish
	default:
		return false
	}
}

// CheckWrite проверяет право до выдачи ошибки If-Match без загрузки документа и назначений.
func (m *DashboardManager) CheckWrite(
	ctx context.Context,
	id uuid.UUID,
	action string,
) error {
	item, err := m.Get(ctx, id)
	if err != nil {
		return err
	}

	if !canWriteDashboard(item.Level, action) {
		return m.AuditDenied(ctx, action)
	}

	return nil
}

func lockDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	revision int64,
	action string,
) (DashboardDraft, error) {
	var draft DashboardDraft

	if _, err := q.LockDashboard(ctx, accessUUID(id)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return draft, models.ErrNotFound
		}

		return draft, err
	}

	// После ожидания блокировки заново читаем назначения.
	withDraft := action == dashboardDraftAction ||
		action == dashboardPublishAction ||
		action == dashboardDuplicateAction

	row, err := readDashboard(ctx, q, id, withDraft)
	if err != nil {
		return draft, err
	}

	if !canWriteDashboard(row.Level, action) {
		return draft, auth.ErrPermissionDenied
	}

	if row.Revision != revision {
		return draft, &models.VersionConflictError{Current: row.Revision}
	}

	return DashboardDraft{
		Name:        row.Name,
		Description: row.Description,
		Definition:  row.Draft,
	}, nil
}

// SaveDraft заменяет документ после проверки прав и общей ревизии.
func (m *DashboardManager) SaveDraft(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DashboardDraft,
) error {
	return m.write(
		ctx,
		id,
		dashboardDraftAction,
		func(q *sqlcgen.Queries) error {
			current, err := lockDashboard(
				ctx,
				q,
				id,
				revision,
				dashboardDraftAction,
			)
			if err != nil {
				return err
			}

			return input.save(ctx, q, id, current.Definition, true)
		},
	)
}

func (d DashboardDraft) save(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	previous []byte,
	keepPublished bool,
) error {
	if err := d.validateAndReplaceSources(
		ctx,
		q,
		id,
		previous,
		keepPublished,
	); err != nil {
		return err
	}

	return q.UpdateDashboardDraft(ctx, sqlcgen.UpdateDashboardDraftParams{
		ID:          accessUUID(id),
		Name:        d.Name,
		Description: d.Description,
		Draft:       d.Definition,
	})
}

// Archive скрывает дашборд для всех ролей, сохраняя документ.
func (m *DashboardManager) Archive(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	return m.write(
		ctx,
		id,
		dashboardArchiveAction,
		func(q *sqlcgen.Queries) error {
			if _, err := lockDashboard(
				ctx,
				q,
				id,
				revision,
				dashboardArchiveAction,
			); err != nil {
				return err
			}

			if err := replaceDashboardSources(
				ctx,
				q,
				id,
				nil,
				nil,
			); err != nil {
				return err
			}

			if err := q.ClearDashboardDeliveries(
				ctx,
				accessUUID(id),
			); err != nil {
				return err
			}

			return q.ArchiveDashboard(ctx, accessUUID(id))
		},
	)
}

// SetAccess атомарно заменяет владельца и все назначения.
func (m *DashboardManager) SetAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DatasetAccess,
) error {
	return m.write(
		ctx,
		id,
		dashboardAccessAction,
		func(q *sqlcgen.Queries) error {
			groups, err := q.LockAccessGroupIDs(ctx, grantIDs(input.Groups))
			if err != nil {
				return err
			}

			if _, lockErr := lockDashboard(
				ctx,
				q,
				id,
				revision,
				dashboardAccessAction,
			); lockErr != nil {
				return lockErr
			}

			if lockErr := input.lockRecipients(
				ctx,
				q,
				len(groups),
			); lockErr != nil {
				return lockErr
			}

			raw, err := json.Marshal(input)
			if err != nil {
				return err
			}

			err = q.UpdateDashboardOwner(
				ctx,
				sqlcgen.UpdateDashboardOwnerParams{
					ID:      accessUUID(id),
					OwnerID: accessUUID(*input.OwnerID),
				},
			)
			if err != nil {
				return err
			}

			err = q.ClearDashboardGrants(ctx, accessUUID(id))
			if err != nil {
				return err
			}

			err = q.InsertDashboardGrants(
				ctx,
				sqlcgen.InsertDashboardGrantsParams{
					DashboardID: accessUUID(id),
					Input:       raw,
				},
			)

			return grantWriteError(err)
		},
	)
}
