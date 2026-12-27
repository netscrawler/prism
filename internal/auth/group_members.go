package auth

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrGroupMemberConflict означает, что выбранная учётка изменилась или исчезла.
var ErrGroupMemberConflict = errors.New("group member changed")

// GroupMemberChange задаёт состояние одной связи для прочитанной ревизии учётки.
type GroupMemberChange struct {
	// UserID указывает локальную учётную запись.
	UserID uuid.UUID `json:"user_id"`
	// Revision — версия учётки при выборе.
	Revision int64 `json:"revision"`
	// Member отличает исключение из группы от пропуска обязательного поля.
	Member *bool `json:"member"`
}

// lockGroupMembers блокирует инициатора и выбранные учётки в общем порядке UUID.
func lockGroupMembers(
	ctx context.Context,
	q *sqlcgen.Queries,
	changes []GroupMemberChange,
	create bool,
) error {
	if len(changes) == 0 {
		return CheckMutationPermission(ctx, q, PermUsersManage)
	}

	principal, ok := PrincipalFrom(ctx)
	if !ok {
		return ErrInvalidCredentials
	}

	ids := make([]pgtype.UUID, 0, len(changes)+1)

	ids = append(ids, pgtype.UUID{Bytes: principal.AccountID, Valid: true})

	revisions := make(map[uuid.UUID]int64, len(changes))

	for _, change := range changes {
		if change.UserID == uuid.Nil || change.Revision < 1 ||
			change.Member == nil {
			return invalidFieldErr(
				"member_changes",
				"required",
				"user_id, positive revision and member are required",
			)
		}

		if create && !*change.Member {
			return invalidFieldErr(
				"member_changes",
				"invalid",
				"cannot remove members during creation",
			)
		}

		if _, duplicate := revisions[change.UserID]; duplicate {
			return invalidFieldErr(
				"member_changes",
				"duplicate",
				"duplicate user_id",
			)
		}

		ids = append(ids, pgtype.UUID{Bytes: change.UserID, Valid: true})
		revisions[change.UserID] = change.Revision
	}

	rows, err := q.LockGroupAccounts(ctx, ids)
	if err != nil {
		return fmt.Errorf("lock group accounts: %w", err)
	}

	if err := CheckMutationPermission(ctx, q, PermUsersManage); err != nil {
		return err
	}

	for _, row := range rows {
		id := uuid.UUID(row.ID.Bytes)
		expected, selected := revisions[id]

		if !selected {
			continue
		}

		if row.Source != sourceLocal {
			return invalidFieldErr(
				"member_changes",
				"ldap_immutable",
				"only local accounts can be changed",
			)
		}

		if row.Revision != expected {
			return ErrGroupMemberConflict
		}

		delete(revisions, id)
	}

	if len(revisions) != 0 {
		return ErrGroupMemberConflict
	}

	return nil
}

// applyGroupMembers повышает ревизии и дополняет аудит только для изменённых связей.
func applyGroupMembers(
	ctx context.Context,
	q *sqlcgen.Queries,
	group pgtype.UUID,
	changes []GroupMemberChange,
	details map[string]any,
) error {
	if len(changes) == 0 {
		return nil
	}

	params := sqlcgen.ApplyGroupMembersParams{GroupID: group}
	for _, change := range changes {
		id := pgtype.UUID{Bytes: change.UserID, Valid: true}
		if *change.Member {
			params.AddIds = append(params.AddIds, id)
		} else {
			params.RemoveIds = append(params.RemoveIds, id)
		}
	}

	rows, err := q.ApplyGroupMembers(ctx, params)
	if err != nil {
		return fmt.Errorf("apply group members: %w", err)
	}

	ids := make([]pgtype.UUID, 0, len(rows))
	added, removed := []uuid.UUID{}, []uuid.UUID{}

	for _, row := range rows {
		ids = append(ids, row.AccountID)
		if row.Member {
			added = append(added, uuid.UUID(row.AccountID.Bytes))
		} else {
			removed = append(removed, uuid.UUID(row.AccountID.Bytes))
		}
	}

	if len(added) > 0 {
		details["members_added"] = added
	}

	if len(removed) > 0 {
		details["members_removed"] = removed
	}

	if _, err := q.BumpAccountsRevision(ctx, ids); err != nil {
		return fmt.Errorf("bump member revisions: %w", err)
	}

	return nil
}
