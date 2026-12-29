package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/singleflight"
)

const (
	datasetAccessAction = "dataset.access"
	datasetObject       = "dataset"
	datasetUse          = "use"
	datasetManage       = "manage"
)

// DatasetManager читает каталог и управляет доступом к наборам данных.
type DatasetManager struct {
	pool      *pgxpool.Pool
	q         *sqlcgen.Queries
	log       *slog.Logger
	runner    *pipeline.Runner
	snapshots store.RunSnapshots
	timeout   time.Duration
	queries   singleflight.Group
	resultDir string
	maxBytes  int64
	notify    func(context.Context, uuid.UUID, string) error
}

// NewDatasetManager создаёт сервис каталога наборов данных.
func NewDatasetManager(
	pool *pgxpool.Pool,
	log *slog.Logger,
	runner *pipeline.Runner,
	snapshots store.RunSnapshots,
	timeout time.Duration,
	storagePath string,
) *DatasetManager {
	m := &DatasetManager{
		pool: pool, q: sqlcgen.New(pool), log: log,
		runner: runner, snapshots: snapshots, timeout: timeout,
	}
	if storagePath != "" {
		m.resultDir = filepath.Join(storagePath, "datasets")
	}

	return m
}

// DatasetItem содержит метаданные набора и доступную часть карточки.
type DatasetItem struct {
	Revision              int64         `json:"-"`
	ID                    uuid.UUID     `json:"id"`
	Name                  string        `json:"name"`
	Description           string        `json:"description"`
	Level                 string        `json:"level"`
	ConnectionWarning     bool          `json:"connection_warning,omitzero"`
	Published             *bool         `json:"published,omitzero"`
	DraftMaterialized     bool          `json:"draft_materialized,omitzero"`
	PublishedMaterialized bool          `json:"published_materialized,omitzero"`
	SizeBytes             int64         `json:"size_bytes,omitzero"`
	LastUpdatedAt         time.Time     `json:"last_updated_at,omitzero"`
	RefreshFailed         bool          `json:"refresh_failed,omitzero"`
	Graph                 *DatasetGraph `json:"graph,omitempty"`
}

// DatasetGrant задаёт уровень для одной учётной записи или группы.
type DatasetGrant struct {
	ID    uuid.UUID `json:"id"`
	Level string    `json:"level"`
}

// DatasetAccess содержит полный набор назначений и ревизию для ETag.
type DatasetAccess struct {
	OwnerID         *uuid.UUID     `json:"owner_id"`
	Everyone        *string        `json:"everyone"`
	Users           []DatasetGrant `json:"users"`
	Groups          []DatasetGrant `json:"groups"`
	Revision        int64          `json:"-"`
	InvalidEveryone bool           `json:"-"`
}

// List возвращает страницу и общее число доступных наборов из одного снимка.
func (m *DatasetManager) List(
	ctx context.Context,
	limit, offset int,
) ([]DatasetItem, int, error) {
	row, err := m.q.ListDatasets(ctx, sqlcgen.ListDatasetsParams{
		Actor:      accessActor(ctx),
		PageSize:   int64(limit),
		PageOffset: int64(offset),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("list datasets: %w", err)
	}

	var items []DatasetItem

	if err := json.Unmarshal(row.Items, &items); err != nil {
		return nil, 0, fmt.Errorf("read dataset items: %w", err)
	}

	return items, int(row.Total), nil
}

// Get возвращает карточку без внутреннего графа для уровня использования.
func (m *DatasetManager) Get(
	ctx context.Context,
	id uuid.UUID,
) (DatasetItem, error) {
	row, err := m.q.GetDataset(
		ctx,
		sqlcgen.GetDatasetParams{Actor: accessActor(ctx), ID: accessUUID(id)},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DatasetItem{}, models.ErrNotFound
	}

	if err != nil {
		return DatasetItem{}, fmt.Errorf("read dataset: %w", err)
	}

	item := DatasetItem{
		Revision:              row.Revision,
		ID:                    id,
		Name:                  row.Name,
		Description:           row.Description,
		Level:                 row.Level,
		ConnectionWarning:     row.ConnectionWarning,
		Published:             &row.Published,
		DraftMaterialized:     row.DraftMaterialized,
		PublishedMaterialized: row.PublishedMaterialized,
		SizeBytes:             row.SizeBytes,
		LastUpdatedAt:         row.LastUpdatedAt.Time.UTC(),
		RefreshFailed:         row.RefreshFailed,
	}
	if row.Graph != nil {
		item.Graph, err = safeDatasetGraph(row.Graph)
	}

	return item, err
}

// GetAccess возвращает назначения только управляющему.
func (m *DatasetManager) GetAccess(
	ctx context.Context,
	id uuid.UUID,
) (DatasetAccess, error) {
	access, err := readDatasetAccess(ctx, m.q, id)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return DatasetAccess{}, m.AuditDenied(ctx, datasetAccessAction)
	}

	return access, err
}

// AuditDenied фиксирует отказ по роли или уровню, не раскрывая объект.
func (m *DatasetManager) AuditDenied(ctx context.Context, action string) error {
	return catalogDenied(ctx, m.pool, m.log, datasetObject, action)
}

func readDatasetAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (DatasetAccess, error) {
	row, err := q.GetDatasetAccess(
		ctx,
		sqlcgen.GetDatasetAccessParams{
			Actor: accessActor(ctx),
			ID:    accessUUID(id),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DatasetAccess{}, models.ErrNotFound
	}

	if err != nil {
		return DatasetAccess{}, fmt.Errorf("read dataset access: %w", err)
	}

	if row.Level != datasetManage {
		return DatasetAccess{}, auth.ErrPermissionDenied
	}

	access := DatasetAccess{Revision: row.Revision}
	if err := json.Unmarshal(row.Assignments, &access); err != nil {
		return DatasetAccess{}, fmt.Errorf("read dataset assignments: %w", err)
	}

	return access, nil
}

// SetAccess заменяет владельца и назначения в одной транзакции с аудитом.
func (m *DatasetManager) SetAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DatasetAccess,
) error {
	event := audit.Event{
		Action:     datasetAccessAction,
		ObjectType: datasetObject,
		ObjectKey:  id.String(),
	}
	err := db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		// Как при удалении группы, сначала блокируем группы, затем набор.
		locked, err := q.LockAccessGroupIDs(ctx, grantIDs(input.Groups))
		if err != nil {
			return fmt.Errorf("lock dataset groups: %w", err)
		}

		_, err = q.LockDataset(ctx, accessUUID(id))
		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("lock dataset: %w", err)
		}

		// Отдельный запрос видит назначения после ожидания блокировки.
		before, err := readDatasetAccess(ctx, q, id)
		if err != nil {
			return err
		}

		if before.Revision != revision {
			return &models.VersionConflictError{Current: before.Revision}
		}

		if lockErr := input.lockRecipients(
			ctx,
			q,
			len(locked),
		); lockErr != nil {
			return lockErr
		}

		if writeErr := replaceDatasetAccess(
			ctx,
			q,
			id,
			input,
		); writeErr != nil {
			return writeErr
		}

		event.Result = audit.ResultSuccess
		event.Details = map[string]any{
			"previous_owner_id": before.OwnerID,
			"new_revision":      revision + 1,
			"assignments":       input,
		}

		return audit.Write(ctx, q, event)
	})

	if _, conflict := errors.AsType[*models.VersionConflictError](
		err,
	); conflict {
		event.Result = audit.ResultConflict
	} else if errors.Is(
		err,
		auth.ErrPermissionDenied,
	) {
		return m.AuditDenied(ctx, datasetAccessAction)
	} else {
		return err
	}

	return audit.WriteStandalone(ctx, m.pool, m.log, event, err)
}

func grantIDs(grants []DatasetGrant) []pgtype.UUID {
	ids := make([]pgtype.UUID, len(grants))
	for i, grant := range grants {
		ids[i] = accessUUID(grant.ID)
	}

	return ids
}

func (input DatasetAccess) lockRecipients(
	ctx context.Context,
	q *sqlcgen.Queries,
	groupCount int,
) error {
	if groupCount != len(input.Groups) {
		return &auth.ValidationError{
			Field: "groups", Code: "invalid_groups",
			Message: "Укажите существующие группы без повторов.",
		}
	}

	if input.InvalidEveryone {
		return &auth.ValidationError{
			Field:   "everyone",
			Code:    "invalid",
			Message: "Укажите общий уровень доступа или null.",
		}
	}

	if input.OwnerID == nil || input.Users == nil || input.Groups == nil {
		return &auth.ValidationError{
			Field:   "access",
			Code:    "required",
			Message: "Укажите владельца и оба списка назначений.",
		}
	}

	owner := accessUUID(*input.OwnerID)
	if err := lockObjectOwner(ctx, q, owner); err != nil {
		return err
	}

	if len(input.Users) > 0 {
		users, err := q.LockDatasetUsers(ctx, grantIDs(input.Users))
		if err != nil {
			return fmt.Errorf("lock grant users: %w", err)
		}

		if len(users) != len(input.Users) {
			return &auth.ValidationError{
				Field:   "users",
				Code:    "invalid_users",
				Message: "Проверьте доступность учётных записей и отсутствие повторов.",
			}
		}
	}

	return nil
}

func replaceDatasetAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	input DatasetAccess,
) error {
	owner := accessUUID(*input.OwnerID)
	if err := q.UpdateDatasetOwner(
		ctx,
		sqlcgen.UpdateDatasetOwnerParams{ID: accessUUID(id), OwnerID: owner},
	); err != nil {
		return fmt.Errorf("update dataset owner: %w", err)
	}

	if err := q.ClearDatasetGrants(ctx, accessUUID(id)); err != nil {
		return fmt.Errorf("clear dataset grants: %w", err)
	}

	raw, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("encode dataset grants: %w", err)
	}

	err = q.InsertDatasetGrants(
		ctx,
		sqlcgen.InsertDatasetGrantsParams{
			DatasetID: accessUUID(id),
			Input:     raw,
		},
	)

	return grantWriteError(err)
}

func grantWriteError(err error) error {
	if failure, ok := errors.AsType[*pgconn.PgError](err); ok {
		switch failure.Code {
		case "22P02", "22P05", "23503", "23505":
			return &auth.ValidationError{
				Field:   "access",
				Code:    "invalid_grants",
				Message: "Проверьте уровни доступа и укажите существующих адресатов без повторов.",
			}
		}
	}

	if err != nil {
		return fmt.Errorf("insert grants: %w", err)
	}

	return nil
}

// ConfigureMonitoring подключает общую квоту и доставку событий наборов.
func (m *DatasetManager) ConfigureMonitoring(
	maxBytes int64,
	notify func(context.Context, uuid.UUID, string) error,
) {
	m.maxBytes = maxBytes
	m.notify = notify
}
