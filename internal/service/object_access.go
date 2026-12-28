package service

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	ownerIDField = "owner_id"
)

func accessUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func accessActor(ctx context.Context) pgtype.UUID {
	principal, _ := auth.PrincipalFrom(ctx)

	return accessUUID(principal.AccountID)
}

// ObjectRights хранит независимые назначения. Отсутствие флага при записи не означает отказ.
type ObjectRights struct {
	View *bool `json:"view"`
	Use  *bool `json:"use"`
	Edit *bool `json:"edit"`
}

func objectRights(mask int32) ObjectRights {
	return ObjectRights{
		View: new(mask&1 != 0),
		Use:  new(mask&2 != 0),
		Edit: new(mask&4 != 0),
	}
}

func (rights ObjectRights) mask(field string) (int32, error) {
	var mask int32

	for i, flag := range []*bool{rights.View, rights.Use, rights.Edit} {
		if flag == nil {
			return 0, &auth.ValidationError{
				Field:   field,
				Code:    "required",
				Message: "Укажите все три права.",
			}
		}

		if *flag {
			mask |= 1 << i
		}
	}

	return mask, nil
}

// ObjectAssignments заменяет владельца, категории прав и список назначенных групп вместе.
type ObjectAssignments struct {
	OwnerID  uuid.UUID    `json:"owner_id"`
	Owner    ObjectRights `json:"owner"`
	Groups   ObjectRights `json:"groups"`
	Everyone ObjectRights `json:"everyone"`
	GroupIDs []uuid.UUID  `json:"group_ids"`
}

// AccessOption содержит только данные, нужные для выбора.
type AccessOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ObjectAccess содержит настройки владельца с ревизией для проверки при записи.
type ObjectAccess struct {
	ObjectAssignments

	Revision        int64          `json:"revision"`
	CreatorID       *uuid.UUID     `json:"creator_id"`
	AvailableGroups []AccessOption `json:"available_groups"`
	AvailableOwners []AccessOption `json:"available_owners"`
}

func accessOptions(
	ctx context.Context,
	q *sqlcgen.Queries,
	result ObjectAccess,
	creator pgtype.UUID,
	ids []pgtype.UUID,
) (ObjectAccess, error) {
	groups, err := q.ListAccessGroups(ctx)
	if err != nil {
		return ObjectAccess{}, fmt.Errorf("list access groups: %w", err)
	}

	owners, err := q.ListObjectOwners(ctx)
	if err != nil {
		return ObjectAccess{}, fmt.Errorf("list owners: %w", err)
	}

	result.AvailableGroups = make([]AccessOption, 0, len(groups))
	result.AvailableOwners = make([]AccessOption, 0, len(owners))
	result.GroupIDs = make([]uuid.UUID, len(ids))

	if creator.Valid {
		result.CreatorID = new(uuid.UUID(creator.Bytes))
	}

	for i, g := range ids {
		result.GroupIDs[i] = g.Bytes
	}

	for _, g := range groups {
		result.AvailableGroups = append(
			result.AvailableGroups,
			AccessOption{ID: g.ID.Bytes, Name: g.Name},
		)
	}

	for _, a := range owners {
		result.AvailableOwners = append(
			result.AvailableOwners,
			AccessOption{ID: a.ID.Bytes, Name: a.Login},
		)
	}

	return result, nil
}

func (input ObjectAssignments) groupIDs() []pgtype.UUID {
	ids := make([]pgtype.UUID, len(input.GroupIDs))
	for i, group := range input.GroupIDs {
		ids[i] = accessUUID(group)
	}

	return ids
}

func (input ObjectAssignments) auditDetails(
	previous pgtype.UUID,
	revision int64,
) map[string]any {
	return map[string]any{
		"previous_owner_id": uuid.UUID(previous.Bytes),
		ownerIDField:        input.OwnerID,
		"revision":          revision,
		"owner":             input.Owner,
		"groups":            input.Groups,
		"everyone":          input.Everyone,
		"group_ids":         input.GroupIDs,
	}
}

type accessMasks struct {
	OwnerID                            pgtype.UUID
	OwnerMask, GroupMask, EveryoneMask int32
}

func (input ObjectAssignments) masks(
	ctx context.Context,
	q *sqlcgen.Queries,
	locked int,
) (accessMasks, error) {
	params := accessMasks{OwnerID: accessUUID(input.OwnerID)}

	var err error

	if params.OwnerMask, err = input.Owner.mask("owner"); err != nil {
		return params, err
	}

	if params.OwnerMask&5 != 5 {
		return params, &auth.ValidationError{
			Field:   "owner",
			Code:    "invalid_owner_rights",
			Message: "Владельцу нужны просмотр и изменение.",
		}
	}

	if params.GroupMask, err = input.Groups.mask("groups"); err != nil {
		return params, err
	}

	if params.EveryoneMask, err = input.Everyone.mask("everyone"); err != nil {
		return params, err
	}

	if input.GroupIDs == nil || locked != len(input.GroupIDs) {
		return params, &auth.ValidationError{
			Field:   "group_ids",
			Code:    "invalid_groups",
			Message: "Укажите существующие группы без повторов.",
		}
	}

	return params, lockObjectOwner(ctx, q, params.OwnerID)
}

func lockObjectOwner(
	ctx context.Context,
	q *sqlcgen.Queries,
	owner pgtype.UUID,
) error {
	_, err := q.LockObjectOwner(ctx, owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return &auth.ValidationError{
			Field:   ownerIDField,
			Code:    "invalid_owner",
			Message: "Учётная запись недоступна или меняется. Повторите попытку или выберите другого владельца.",
		}
	}

	if err != nil {
		return fmt.Errorf("lock owner: %w", err)
	}

	return nil
}
