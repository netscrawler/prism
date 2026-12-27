package service

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// SourceAccess меняет назначения независимо от версии реквизитов.
type SourceAccess struct {
	pool       connection.TxPool
	resource   string
	permission auth.Perm
}

func ConnectionAccess(pool connection.TxPool) SourceAccess {
	return SourceAccess{pool, "connection", auth.PermConnectionsManage}
}

func (w *SecretWriter) Access() SourceAccess {
	return SourceAccess{w.pool, "secret", auth.PermSecretsManage}
}

func readSourceAccess(
	ctx context.Context,
	q *sqlcgen.Queries,
	resource string,
	id uuid.UUID,
) (sqlcgen.GetSourceAccessRow, error) {
	scope := connection.ScopeFrom(ctx)
	row, err := q.GetSourceAccess(
		ctx,
		sqlcgen.GetSourceAccessParams{
			Actor:    accessActor(ctx),
			ID:       accessUUID(id),
			Resource: resource,
			ReportID: pgtype.UUID{
				Bytes: scope.ReportID,
				Valid: scope.ReportID != uuid.Nil,
			},
			DraftID: pgtype.UUID{
				Bytes: scope.DraftID,
				Valid: scope.DraftID != uuid.Nil,
			},
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return row, models.ErrNotFound
	}

	if err != nil {
		return row, fmt.Errorf("read source access: %w", err)
	}

	return row, nil
}

func (s SourceAccess) Get(
	ctx context.Context,
	id uuid.UUID,
) (ObjectAccess, error) {
	q := sqlcgen.New(s.pool)

	policy, err := readSourceAccess(ctx, q, s.resource, id)
	if err != nil {
		return ObjectAccess{}, err
	}

	if !policy.CanManage {
		return ObjectAccess{}, auth.ErrPermissionDenied
	}

	a := policy.SourceAccess

	return accessOptions(ctx, q, ObjectAccess{
		OwnerID:  a.OwnerID.Bytes,
		Owner:    objectRights(a.OwnerMask),
		Groups:   objectRights(a.GroupMask),
		Everyone: objectRights(a.EveryoneMask),
		Revision: a.Revision,
	}, a.CreatorID, policy.GroupIds)
}

func (s SourceAccess) Set(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ObjectAssignments,
) error {
	return db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			s.permission,
		); err != nil {
			return err
		}

		ids := input.groupIDs()

		locked, err := q.LockAccessGroupIDs(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock source groups: %w", err)
		}

		// После ожидания блокировки заново читаем права отдельным запросом.
		if s.resource == "connection" {
			_, err = q.LockConnectionAccess(ctx, accessUUID(id))
		} else {
			_, err = q.LockSecretAccess(ctx, accessUUID(id))
		}

		if errors.Is(err, pgx.ErrNoRows) {
			return models.ErrNotFound
		}

		if err != nil {
			return fmt.Errorf("lock source: %w", err)
		}

		policy, err := readSourceAccess(ctx, q, s.resource, id)
		if err != nil {
			return err
		}

		if !policy.CanManage {
			return auth.ErrPermissionDenied
		}

		a := policy.SourceAccess
		if a.Revision != revision {
			return &models.VersionConflictError{Current: a.Revision}
		}

		masks, err := input.masks(ctx, q, len(locked))
		if err != nil {
			return err
		}

		if err = q.UpdateSourceAccess(
			ctx,
			sqlcgen.UpdateSourceAccessParams{
				ID:           a.ID,
				OwnerID:      masks.OwnerID,
				OwnerMask:    masks.OwnerMask,
				GroupMask:    masks.GroupMask,
				EveryoneMask: masks.EveryoneMask,
			},
		); err != nil {
			return fmt.Errorf("update source access: %w", err)
		}

		if err = q.ReplaceSourceAccessGroups(
			ctx,
			sqlcgen.ReplaceSourceAccessGroupsParams{SourceID: a.ID, Ids: ids},
		); err != nil {
			return fmt.Errorf("replace source groups: %w", err)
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
