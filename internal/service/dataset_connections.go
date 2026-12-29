package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func datasetConnectionRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (int64, error) {
	row, err := q.DatasetConnectionManager(
		ctx,
		sqlcgen.DatasetConnectionManagerParams{
			Actor: accessActor(ctx),
			ID:    accessUUID(id),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, models.ErrNotFound
	}

	if err != nil {
		return 0, fmt.Errorf("read dataset connection owner: %w", err)
	}

	if !row.CanManage {
		return 0, auth.ErrPermissionDenied
	}

	return row.Revision, nil
}

func datasetApproval(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, connectionID uuid.UUID,
) ([]byte, int64, error) {
	row, err := q.GetDataset(
		ctx,
		sqlcgen.GetDatasetParams{Actor: accessActor(ctx), ID: accessUUID(id)},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, models.ErrNotFound
	}

	if err != nil {
		return nil, 0, fmt.Errorf("read dataset draft: %w", err)
	}

	// Скрытый объект пары даёт 404 до проверки полномочий на видимый.
	revision, err := datasetConnectionRevision(ctx, q, connectionID)
	if err != nil {
		return nil, 0, err
	}

	if row.Level == datasetUse {
		return nil, 0, auth.ErrPermissionDenied
	}

	return row.Graph, revision, nil
}

// CheckConnectionManager проверяет видимость до разбора If-Match.
func (m *DatasetManager) CheckConnectionManager(
	ctx context.Context,
	id, connectionID uuid.UUID,
) error {
	_, _, err := datasetApproval(ctx, m.q, id, connectionID)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return m.AuditDenied(ctx, "dataset.connection")
	}

	return err
}

// SetConnection подтверждает текущую ревизию подключения. Нулевая ревизия означает отзыв.
func (m *DatasetManager) SetConnection(
	ctx context.Context,
	id, connectionID uuid.UUID,
	revision int64,
	write bool,
) error {
	event := audit.Event{
		Action:     "dataset.connection",
		ObjectType: datasetObject,
		ObjectKey:  id.String(),
		Details: map[string]any{
			"connection_id": connectionID,
			"approved":      revision != 0,
			"write":         write,
		},
	}
	err := db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermConnectionsManage,
		); err != nil {
			return err
		}

		if revision == 0 {
			// Отзыв не зависит от видимости набора и сериализуется с проверками источников.
			if _, err := q.LockConnectionAccess(
				ctx,
				accessUUID(connectionID),
			); err != nil {
				return err
			}

			if _, err := datasetConnectionRevision(
				ctx,
				q,
				connectionID,
			); err != nil {
				return err
			}

			if err := q.RevokeDatasetConnection(
				ctx,
				sqlcgen.RevokeDatasetConnectionParams{
					DatasetID:    accessUUID(id),
					ConnectionID: accessUUID(connectionID),
				},
			); err != nil {
				return err
			}
		} else if err := approveDatasetConnection(ctx, q, id, connectionID, revision, write); err != nil {
			return err
		}

		event.Result = audit.ResultSuccess

		return audit.Write(ctx, q, event)
	})
	_, conflict := errors.AsType[*models.VersionConflictError](err)

	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return models.ErrNotFound
	case errors.Is(err, auth.ErrPermissionDenied):
		return m.AuditDenied(ctx, "dataset.connection")
	case conflict:
		event.Result = audit.ResultConflict

		return audit.WriteStandalone(ctx, m.pool, m.log, event, err)
	}

	return err
}

func approveDatasetConnection(
	ctx context.Context,
	q *sqlcgen.Queries,
	id, connectionID uuid.UUID,
	revision int64,
	write bool,
) error {
	if _, err := q.LockDataset(ctx, accessUUID(id)); err != nil {
		return err
	}

	if _, err := q.LockDatasetConnection(
		ctx,
		accessUUID(connectionID),
	); err != nil {
		return err
	}

	// Отдельный запрос видит смену владельца или назначения за время ожидания.
	raw, current, err := datasetApproval(ctx, q, id, connectionID)
	if err != nil {
		return err
	}

	if current != revision {
		return &models.VersionConflictError{Current: current}
	}

	var draft dsl.Dataset

	if err = json.Unmarshal(raw, &draft); err != nil {
		return fmt.Errorf("decode dataset draft: %w", err)
	}

	if write {
		storage, lockErr := q.LockDatasetStorage(ctx, draft.StorageConnection)
		if lockErr != nil {
			return lockErr
		}

		if storage != accessUUID(connectionID) {
			return models.ErrNotFound
		}

		return q.ApproveDatasetWrite(ctx, sqlcgen.ApproveDatasetWriteParams{
			DatasetID:    accessUUID(id),
			ConnectionID: storage,
		})
	}

	ids, err := store.DatasetConnectionIDs(ctx, q, draft.Nodes)
	if errors.Is(err, connection.ErrNotFound) {
		return models.ErrNotFound
	}

	if err != nil {
		return err
	}

	if !slices.Contains(ids, connectionID) {
		return models.ErrNotFound
	}

	return q.ApproveDatasetConnection(
		ctx,
		sqlcgen.ApproveDatasetConnectionParams{
			DatasetID:    accessUUID(id),
			ConnectionID: accessUUID(connectionID),
		},
	)
}
