package service

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DeliveryAccess меняет назначения независимо от настроек доставки.
type DeliveryAccess struct {
	pool     connection.TxPool
	resource string
}

func NewDeliveryAccess(pool connection.TxPool, resource string) DeliveryAccess {
	return DeliveryAccess{pool, resource}
}

func readDeliveryAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	resource string,
	id uuid.UUID,
) (sqlcgen.GetDeliveryAccessRow, error) {
	row, err := q.GetDeliveryAccess(
		ctx,
		sqlcgen.GetDeliveryAccessParams{
			Actor:    accessActor(ctx),
			ID:       accessUUID(id),
			Resource: resource,
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, models.ErrNotFound
	}

	if err != nil {
		return row, fmt.Errorf("read delivery access: %w", err)
	}

	if !row.CanManage {
		return row, auth.ErrPermissionDenied
	}

	return row, nil
}

func (s DeliveryAccess) Get(
	ctx context.Context,
	id uuid.UUID,
) (ObjectAccess, error) {
	q := sqlcgen.New(s.pool)

	policy, err := readDeliveryAccess(ctx, q, s.resource, id)
	if err != nil {
		return ObjectAccess{}, err
	}

	a := policy.DeliveryAccess

	ids, err := q.EligibleDeliveryOwners(
		ctx,
		sqlcgen.EligibleDeliveryOwnersParams{ObjectID: a.ID},
	)
	if err != nil {
		return ObjectAccess{}, fmt.Errorf("list delivery owners: %w", err)
	}

	eligible := make(map[uuid.UUID]bool, len(ids))
	for _, owner := range ids {
		eligible[owner.Bytes] = true
	}

	result, err := accessOptions(ctx, q, ObjectAccess{
		OwnerID:  a.OwnerID.Bytes,
		Owner:    objectRights(a.OwnerMask),
		Groups:   objectRights(a.GroupMask),
		Everyone: objectRights(a.EveryoneMask),
		Revision: a.Revision,
	}, a.CreatorID, policy.GroupIds)

	result.AvailableOwners = slices.DeleteFunc(
		result.AvailableOwners,
		func(o AccessOption) bool {
			return !eligible[o.ID]
		},
	)

	return result, err
}

func (s DeliveryAccess) Set(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ObjectAssignments,
) error {
	return db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermManageDelivery,
		); err != nil {
			return err
		}

		ids := input.groupIDs()

		locked, err := q.LockAccessGroupIDs(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock delivery groups: %w", err)
		}

		// После ожидания блокировки заново читаем права отдельным запросом.
		switch s.resource {
		case "recipient":
			_, err = q.LockRecipient(ctx, accessUUID(id))
		case "cron":
			_, err = q.LockCron(ctx, accessUUID(id))
		case "chat":
			_, err = q.LockChat(ctx, accessUUID(id))
		case "alert_rule":
			_, err = q.LockAlertRule(ctx, accessUUID(id))
		default:
			return models.ErrNotFound
		}

		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("lock delivery: %w", err)
		}

		policy, err := readDeliveryAccess(ctx, q, s.resource, id)
		if err != nil {
			return err
		}

		a := policy.DeliveryAccess
		if a.Revision != revision {
			return &models.VersionConflictError{Current: a.Revision}
		}

		masks, err := input.masks(ctx, q, len(locked))
		if err != nil {
			return err
		}

		// Роль получателя передачи проверяем после блокировки его учётной записи.
		eligible, err := q.EligibleDeliveryOwners(
			ctx,
			sqlcgen.EligibleDeliveryOwnersParams{
				ObjectID:  a.ID,
				Candidate: masks.OwnerID,
			},
		)
		if err != nil {
			return fmt.Errorf("check delivery owner: %w", err)
		}

		if len(eligible) == 0 {
			return &auth.ValidationError{
				Field:   ownerIDField,
				Code:    "invalid_owner",
				Message: "Владельцу нужны полномочия для управления доставкой и доступ к выбранному охвату.",
			}
		}

		if err = q.UpdateDeliveryAccess(
			ctx,
			sqlcgen.UpdateDeliveryAccessParams{
				ID:           a.ID,
				OwnerID:      masks.OwnerID,
				OwnerMask:    masks.OwnerMask,
				GroupMask:    masks.GroupMask,
				EveryoneMask: masks.EveryoneMask,
			},
		); err != nil {
			return fmt.Errorf("update delivery access: %w", err)
		}

		if err = q.ReplaceDeliveryAccessGroups(
			ctx,
			sqlcgen.ReplaceDeliveryAccessGroupsParams{
				DeliveryID: a.ID,
				Ids:        ids,
			},
		); err != nil {
			return fmt.Errorf("replace delivery groups: %w", err)
		}

		return audit.Write(
			ctx,
			q,
			audit.Event{
				Action:     s.resource + ".access",
				ObjectType: s.resource,
				ObjectKey:  id.String(),
				Result:     audit.ResultSuccess,
				Details:    input.auditDetails(a.OwnerID, revision+1),
			},
		)
	})
}
