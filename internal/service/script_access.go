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
)

func readScriptAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (sqlcgen.GetScriptAccessRow, error) {
	access, err := q.GetScriptAccess(
		ctx,
		sqlcgen.GetScriptAccessParams{
			Actor:    accessActor(ctx),
			PublicID: accessUUID(id),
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
	row, err := q.LockScript(ctx, accessUUID(id))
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

// GetAccess читает назначения и варианты выбора для владельца и администратора.
func (m *ScriptManager) GetAccess(
	ctx context.Context,
	id uuid.UUID,
) (ObjectAccess, error) {
	if err := checkScriptRead(ctx); err != nil {
		return ObjectAccess{}, err
	}

	policy, err := readScriptAccess(ctx, m.q, id)
	if err != nil {
		return ObjectAccess{}, err
	}

	a := policy.ScriptAccess
	if !policy.CanManage {
		return ObjectAccess{}, auth.ErrPermissionDenied
	}

	return accessOptions(ctx, m.q, ObjectAccess{
		OwnerID:  a.OwnerID.Bytes,
		Owner:    objectRights(a.OwnerMask),
		Groups:   objectRights(a.GroupMask),
		Everyone: objectRights(a.EveryoneMask),
		Revision: a.Revision,
	}, a.CreatorID, policy.GroupIds)
}

// SetAccess меняет только права. Передача не затрагивает исходное авторство.
func (m *ScriptManager) SetAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ObjectAssignments,
) error {
	const action = "script.access"

	return m.write(ctx, action, func(q *sqlcgen.Queries) error {
		ids := input.groupIDs()

		locked, err := q.LockAccessGroupIDs(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock script groups: %w", err)
		}

		row, policy, err := lockScriptAccess(ctx, q, id)
		if err != nil {
			return err
		}

		a := policy.ScriptAccess
		if !policy.CanManage {
			return auth.ErrPermissionDenied
		}

		if a.Revision != revision {
			return &models.VersionConflictError{Current: a.Revision}
		}

		masks, err := input.masks(ctx, q, len(locked))
		if err != nil {
			return err
		}

		params := sqlcgen.UpdateScriptAccessParams{
			ScriptID:     row.ID,
			OwnerID:      masks.OwnerID,
			OwnerMask:    masks.OwnerMask,
			GroupMask:    masks.GroupMask,
			EveryoneMask: masks.EveryoneMask,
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
			Details:    input.auditDetails(a.OwnerID, revision+1),
		})
	})
}
