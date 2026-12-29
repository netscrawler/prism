package service

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	libraryObject = "library_panel"
	libraryUpdate = "library_panel.update"
	libraryAccess = "library_panel.access"
)

// LibraryPanel содержит текущую версию панели. В каталоге тело опущено.
type LibraryPanel struct {
	ID       uuid.UUID      `json:"id"`
	Name     string         `json:"name"`
	Level    string         `json:"level"`
	Version  int64          `json:"version"`
	Revision int64          `json:"revision"`
	Panel    jsontext.Value `json:"panel,omitempty"`
}

// LibraryPanelWrite задаёт содержимое новой версии без свойств экземпляра.
type LibraryPanelWrite struct {
	MaxBodyBytes int64          `json:"-"`
	Name         string         `json:"name"`
	Panel        jsontext.Value `json:"panel"`
}

// LibraryVersion сохраняет имя и полный снимок на момент записи.
type LibraryVersion struct {
	LibraryPanelWrite

	Version   int64     `json:"version"`
	CreatedBy uuid.UUID `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// ListLibraryPanels возвращает доступные панели без графов.
func (m *DashboardManager) ListLibraryPanels(
	ctx context.Context,
	limit, offset int,
) ([]LibraryPanel, int, error) {
	row, err := m.q.ListLibraryPanels(ctx, sqlcgen.ListLibraryPanelsParams{
		Actor:      accessActor(ctx),
		PageSize:   int64(limit),
		PageOffset: int64(offset),
	})
	if err != nil {
		return nil, 0, err
	}

	var items []LibraryPanel

	if err := json.Unmarshal(row.Items, &items); err != nil {
		return nil, 0, err
	}

	return items, int(row.Total), nil
}

// LibraryVersions возвращает историю панели от новых версий к старым.
func (m *DashboardManager) LibraryVersions(
	ctx context.Context,
	id uuid.UUID,
	limit, offset int,
) ([]LibraryVersion, int, error) {
	row, err := m.q.ListLibraryVersions(ctx, sqlcgen.ListLibraryVersionsParams{
		ID:         accessUUID(id),
		Actor:      accessActor(ctx),
		PageSize:   int64(limit),
		PageOffset: int64(offset),
	})

	return datasetPage[LibraryVersion](row.Level, row.Items, row.Total, err)
}

// GetLibraryPanel читает актуальное содержимое и полномочия автора.
func (m *DashboardManager) GetLibraryPanel(
	ctx context.Context,
	id uuid.UUID,
) (LibraryPanel, error) {
	return readLibraryPanel(ctx, m.q, id)
}

func readLibraryPanel(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (LibraryPanel, error) {
	row, err := q.GetLibraryPanel(
		ctx,
		sqlcgen.GetLibraryPanelParams{
			ID:    accessUUID(id),
			Actor: accessActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LibraryPanel{}, models.ErrNotFound
	}

	if err != nil {
		return LibraryPanel{}, err
	}

	return LibraryPanel{
		ID:       id,
		Name:     row.Name,
		Level:    row.Level,
		Revision: row.Revision,
		Version:  row.Version,
		Panel:    row.Panel,
	}, nil
}

func lockLibraryPanel(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (LibraryPanel, error) {
	// Сохранение уже держит дашборд, а обновление библиотеки берёт блокировки в обратном порядке.
	_, err := q.ShareLibraryPanel(
		ctx,
		sqlcgen.ShareLibraryPanelParams{
			ID:    accessUUID(id),
			Actor: accessActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return LibraryPanel{}, models.ErrNotFound
	}

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	if ok && pgErr.Code == "55P03" {
		return LibraryPanel{}, &models.VersionConflictError{}
	}

	if err != nil {
		return LibraryPanel{}, err
	}

	return readLibraryPanel(ctx, q, id)
}

func (input LibraryPanelWrite) validate(
	ctx context.Context,
	q *sqlcgen.Queries,
) error {
	if err := checkCatalogName(
		input.Name,
		"",
		"Укажите название библиотечной панели.",
	); err != nil {
		return err
	}

	panel, result := dsl.ValidateLibraryPanel(input.Panel)
	if !result.Valid {
		issue := result.Fields[0]

		return &auth.ValidationError{
			Field:   "panel" + issue.Path,
			Code:    issue.Code,
			Message: issue.Message,
		}
	}

	if len(panel.Nodes) == 0 {
		return nil
	}

	ctx = connection.WithScope(ctx, connection.Scope{})

	_, check, err := store.ValidateReportReferences(
		ctx,
		q,
		dsl.Report{Nodes: panel.Nodes},
		accessActor(ctx).Bytes,
	)
	if err != nil {
		return err
	}

	if !check.Valid {
		return &auth.ValidationError{
			Field:   "panel/nodes",
			Code:    invalidSourceCode,
			Message: "Проверьте источники панели и разрешения на их использование.",
		}
	}

	return nil
}

// AuditLibraryDenied фиксирует отказ без графа и идентификатора скрытого объекта.
func (m *DashboardManager) AuditLibraryDenied(
	ctx context.Context,
	action string,
) error {
	return catalogDenied(ctx, m.pool, m.log, libraryObject, action)
}

func (m *DashboardManager) writeLibrary(
	ctx context.Context,
	id uuid.UUID,
	action string,
	write func(*sqlcgen.Queries) error,
) error {
	event := audit.Event{
		ObjectType: libraryObject,
		ObjectKey:  id.String(),
		Action:     action,
	}

	return writeCatalog(ctx, m.pool, m.log, auth.PermReportsWrite, event, write)
}

func canWriteLibrary(level string, manage bool) bool {
	if manage {
		return level == string(sqlcgen.DashboardLevelManage)
	}

	return canWriteDashboard(level, dashboardDraftAction)
}

// CheckLibraryWrite проверяет права до проверки заголовка If-Match.
func (m *DashboardManager) CheckLibraryWrite(
	ctx context.Context,
	id uuid.UUID,
	manage bool,
) error {
	p, err := m.GetLibraryPanel(ctx, id)
	if err != nil {
		return err
	}

	if canWriteLibrary(p.Level, manage) {
		return nil
	}

	if manage {
		return m.AuditLibraryDenied(ctx, libraryAccess)
	}

	return m.AuditLibraryDenied(ctx, libraryUpdate)
}

func lockLibraryWrite(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	revision int64,
	manage bool,
) (LibraryPanel, error) {
	if _, err := q.LockLibraryPanel(ctx, accessUUID(id)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LibraryPanel{}, models.ErrNotFound
		}

		return LibraryPanel{}, err
	}

	p, err := readLibraryPanel(ctx, q, id)
	if err != nil {
		return LibraryPanel{}, err
	}

	if !canWriteLibrary(p.Level, manage) {
		return LibraryPanel{}, auth.ErrPermissionDenied
	}

	if p.Revision != revision {
		return LibraryPanel{}, &models.VersionConflictError{Current: p.Revision}
	}

	return p, nil
}

func (input LibraryPanelWrite) insert(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	version int64,
) error {
	if err := input.validate(ctx, q); err != nil {
		return err
	}

	return q.InsertLibraryVersion(ctx, sqlcgen.InsertLibraryVersionParams{
		PanelID:   accessUUID(id),
		Version:   version,
		Name:      input.Name,
		Panel:     input.Panel,
		CreatedBy: accessActor(ctx),
	})
}

// CreateLibraryPanel сохраняет первую версию с автором в качестве владельца.
func (m *DashboardManager) CreateLibraryPanel(
	ctx context.Context,
	input LibraryPanelWrite,
) (uuid.UUID, error) {
	id := uuid.New()

	err := m.writeLibrary(
		ctx,
		id,
		"library_panel.create",
		func(q *sqlcgen.Queries) error {
			if err := q.CreateLibraryPanel(
				ctx,
				sqlcgen.CreateLibraryPanelParams{
					ID:      accessUUID(id),
					OwnerID: accessActor(ctx),
				},
			); err != nil {
				return err
			}

			return input.insert(ctx, q, id, 1)
		},
	)
	if err != nil {
		return uuid.Nil, err
	}

	return id, nil
}

// SaveLibraryPanel выпускает версию вместе со всеми связанными изменениями.
func (m *DashboardManager) SaveLibraryPanel(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input LibraryPanelWrite,
) error {
	return m.writeLibrary(
		ctx,
		id,
		libraryUpdate,
		func(q *sqlcgen.Queries) error {
			p, err := lockLibraryWrite(ctx, q, id, revision, false)
			if err != nil {
				return err
			}

			// Проверка наборов удерживает блокировку публикаций до конца транзакции.
			// Как и при автосохранении, сначала блокируем дашборды.
			ids, lockErr := q.LockLibraryDashboards(ctx, id.String())
			if lockErr != nil {
				return lockErr
			}

			p.Name, p.Panel = input.Name, input.Panel
			p.Version, p.Revision = p.Version+1, p.Revision+1

			if err := input.insert(ctx, q, id, p.Version); err != nil {
				return err
			}

			if err := q.AdvanceLibraryPanel(ctx, accessUUID(id)); err != nil {
				return err
			}

			return applyLibraryPanel(ctx, q, p, ids, input.MaxBodyBytes)
		},
	)
}

// GetLibraryAccess читает владельца и назначения только с правом управления.
func (m *DashboardManager) GetLibraryAccess(
	ctx context.Context,
	id uuid.UUID,
) (DatasetAccess, error) {
	row, err := m.q.GetLibraryAccess(
		ctx,
		sqlcgen.GetLibraryAccessParams{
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

	if row.Level != string(sqlcgen.DashboardLevelManage) {
		return DatasetAccess{}, m.AuditLibraryDenied(ctx, libraryAccess)
	}

	access := DatasetAccess{Revision: row.Revision}
	if err := json.Unmarshal(row.Assignments, &access); err != nil {
		return DatasetAccess{}, err
	}

	return access, nil
}

// SetLibraryAccess обновляет ревизию назначений без выпуска новой версии панели.
func (m *DashboardManager) SetLibraryAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DatasetAccess,
) error {
	return m.writeLibrary(
		ctx,
		id,
		libraryAccess,
		func(q *sqlcgen.Queries) error {
			groups, groupErr := q.LockAccessGroupIDs(
				ctx,
				grantIDs(input.Groups),
			)
			if groupErr != nil {
				return groupErr
			}

			if _, err := lockLibraryWrite(
				ctx,
				q,
				id,
				revision,
				true,
			); err != nil {
				return err
			}

			if err := input.lockRecipients(ctx, q, len(groups)); err != nil {
				return err
			}

			raw, err := json.Marshal(input)
			if err != nil {
				return err
			}

			if err := q.UpdateLibraryOwner(
				ctx,
				sqlcgen.UpdateLibraryOwnerParams{
					ID:      accessUUID(id),
					OwnerID: accessUUID(*input.OwnerID),
				},
			); err != nil {
				return err
			}

			if err := q.ClearLibraryGrants(ctx, accessUUID(id)); err != nil {
				return err
			}

			return grantWriteError(
				q.InsertLibraryGrants(
					ctx,
					sqlcgen.InsertLibraryGrantsParams{
						PanelID: accessUUID(id),
						Input:   raw,
					},
				),
			)
		},
	)
}
