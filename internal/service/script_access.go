package service

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ScriptRights хранит независимые назначения. Отсутствие флага при записи не означает отказ.
type ScriptRights struct {
	View *bool `json:"view"`
	Use  *bool `json:"use"`
	Edit *bool `json:"edit"`
}

func scriptRights(mask int32) ScriptRights {
	return ScriptRights{
		View: new(mask&1 != 0),
		Use:  new(mask&2 != 0),
		Edit: new(mask&4 != 0),
	}
}

func (rights ScriptRights) mask(field string) (int32, error) {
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

// ScriptAssignments заменяет владельца, категории прав и список назначенных групп вместе.
type ScriptAssignments struct {
	OwnerID  uuid.UUID    `json:"owner_id"`
	Owner    ScriptRights `json:"owner"`
	Groups   ScriptRights `json:"groups"`
	Everyone ScriptRights `json:"everyone"`
	GroupIDs []uuid.UUID  `json:"group_ids"`
}

// ScriptAccessOption содержит только данные, нужные для выбора.
type ScriptAccessOption struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ScriptAccess содержит настройки владельца с отдельной от кода ревизией.
type ScriptAccess struct {
	ScriptAssignments

	Revision        int64                `json:"revision"`
	CreatorID       *uuid.UUID           `json:"creator_id"`
	AvailableGroups []ScriptAccessOption `json:"available_groups"`
	AvailableOwners []ScriptAccessOption `json:"available_owners"`
}

func scriptActions(
	ctx context.Context,
	policy sqlcgen.GetScriptAccessRow,
) auth.ScriptActions {
	return auth.NewScriptActions(
		policy.Mask,
		policy.ScriptAccess.OwnerID == scriptActor(ctx),
	)
}

func readScriptAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (sqlcgen.GetScriptAccessRow, error) {
	access, err := q.GetScriptAccess(
		ctx,
		sqlcgen.GetScriptAccessParams{
			Actor:    scriptActor(ctx),
			PublicID: scriptUUID(id),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return access, models.ErrNotFound
	}

	if err != nil {
		return access, fmt.Errorf("read script access: %w", err)
	}

	return access, nil
}

// Блокировка скрипта сериализует изменения кода, назначений и удаление.
// Отдельный SELECT видит отзыв прав, завершившийся во время ожидания.
func lockScriptAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (sqlcgen.LuaScript, sqlcgen.GetScriptAccessRow, error) {
	row, err := q.LockScript(ctx, scriptUUID(id))
	if errors.Is(err, pgx.ErrNoRows) {
		return row, sqlcgen.GetScriptAccessRow{}, models.ErrNotFound
	}

	if err != nil {
		return row, sqlcgen.GetScriptAccessRow{}, fmt.Errorf(
			"lock script: %w",
			err,
		)
	}

	policy, err := readScriptAccess(ctx, q, id)

	return row, policy, err
}

// GetAccess читает назначения и варианты выбора только для владельца.
func (m *ScriptManager) GetAccess(
	ctx context.Context,
	id uuid.UUID,
) (ScriptAccess, error) {
	if err := checkScriptRead(ctx); err != nil {
		return ScriptAccess{}, err
	}

	policy, err := readScriptAccess(ctx, m.q, id)
	if err != nil {
		return ScriptAccess{}, err
	}

	a := policy.ScriptAccess
	if !scriptActions(ctx, policy).Manage {
		return ScriptAccess{}, auth.ErrPermissionDenied
	}

	groups, err := m.q.ListAccessGroups(ctx)
	if err != nil {
		return ScriptAccess{}, fmt.Errorf("list script groups: %w", err)
	}

	owners, err := m.q.ListScriptOwners(ctx)
	if err != nil {
		return ScriptAccess{}, fmt.Errorf("list script owners: %w", err)
	}

	result := ScriptAccess{
		OwnerID:         a.OwnerID.Bytes,
		Owner:           scriptRights(a.OwnerMask),
		Groups:          scriptRights(a.GroupMask),
		Everyone:        scriptRights(a.EveryoneMask),
		GroupIDs:        make([]uuid.UUID, len(policy.GroupIds)),
		AvailableGroups: make([]ScriptAccessOption, 0, len(groups)),
		AvailableOwners: make([]ScriptAccessOption, 0, len(owners)),
		Revision:        a.Revision,
	}
	if a.CreatorID.Valid {
		result.CreatorID = new(uuid.UUID(a.CreatorID.Bytes))
	}

	for i, g := range policy.GroupIds {
		result.GroupIDs[i] = g.Bytes
	}

	for _, g := range groups {
		result.AvailableGroups = append(
			result.AvailableGroups,
			ScriptAccessOption{ID: g.ID.Bytes, Name: g.Name},
		)
	}

	for _, a := range owners {
		result.AvailableOwners = append(
			result.AvailableOwners,
			ScriptAccessOption{ID: a.ID.Bytes, Name: a.Login},
		)
	}

	return result, nil
}

func (input ScriptAssignments) update(
	scriptID int32,
) (sqlcgen.UpdateScriptAccessParams, error) {
	params := sqlcgen.UpdateScriptAccessParams{
		ScriptID: scriptID,
		OwnerID:  scriptUUID(input.OwnerID),
	}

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

	params.EveryoneMask, err = input.Everyone.mask("everyone")

	return params, err
}

// SetAccess меняет только права. Передача не затрагивает исходное авторство.
func (m *ScriptManager) SetAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ScriptAssignments,
) error {
	const action = "script.access"

	return m.write(ctx, action, func(q *sqlcgen.Queries) error {
		ids := make([]pgtype.UUID, len(input.GroupIDs))
		for i, g := range input.GroupIDs {
			ids[i] = scriptUUID(g)
		}

		locked, err := q.LockAccessGroupIDs(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock script groups: %w", err)
		}

		row, policy, err := lockScriptAccess(ctx, q, id)
		if err != nil {
			return err
		}

		a := policy.ScriptAccess
		if !scriptActions(ctx, policy).Manage {
			return auth.ErrPermissionDenied
		}

		if a.Revision != revision {
			return &models.VersionConflictError{Current: a.Revision}
		}

		params, err := input.update(row.ID)
		if err != nil {
			return err
		}

		if input.GroupIDs == nil || len(locked) != len(ids) {
			return &auth.ValidationError{
				Field:   "group_ids",
				Code:    "invalid_groups",
				Message: "Укажите существующие группы без повторов.",
			}
		}

		_, err = q.LockScriptOwner(ctx, params.OwnerID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &auth.ValidationError{
				Field:   "owner_id",
				Code:    "invalid_owner",
				Message: "Учётная запись недоступна или меняется. Повторите попытку или выберите другого владельца.",
			}
		}

		if err != nil {
			return fmt.Errorf("lock script owner: %w", err)
		}

		if err := q.UpdateScriptAccess(ctx, params); err != nil {
			return fmt.Errorf("update script access: %w", err)
		}

		if err := q.ReplaceScriptAccessGroups(
			ctx,
			sqlcgen.ReplaceScriptAccessGroupsParams{ScriptID: row.ID, Ids: ids},
		); err != nil {
			return fmt.Errorf("replace script groups: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action:     action,
			ObjectType: scriptObjectType,
			ObjectKey:  row.Name,
			Result:     audit.ResultSuccess,
			Details: map[string]any{
				"previous_owner_id": uuid.UUID(a.OwnerID.Bytes),
				"owner_id":          input.OwnerID,
				"revision":          revision + 1,
				"owner":             input.Owner,
				"groups":            input.Groups,
				"everyone":          input.Everyone,
				"group_ids":         input.GroupIDs,
			},
		})
	})
}
