package service

import (
	"context"
	"errors"
	"fmt"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Повторное чтение после блокировки видит отзыв прав во время ожидания.
func checkReportPolicy(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	manage bool,
) (sqlcgen.ReportAccessPolicyRow, error) {
	row, err := q.ReportAccessPolicy(
		ctx,
		sqlcgen.ReportAccessPolicyParams{ID: id, Actor: accessActor(ctx)},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, models.ErrNotFound
	}

	if err != nil {
		return row, fmt.Errorf("read report policy: %w", err)
	}

	return row, checkReportActions(
		row.Mask,
		row.Active,
		row.Archived,
		manage && !row.IsManager,
	)
}

func checkReportActions(mask int32, active, archived, denied bool) error {
	if mask&5 != 5 && (mask&3 == 0 || !active || archived) {
		return models.ErrNotFound
	}

	if mask&5 != 5 || denied {
		return auth.ErrPermissionDenied
	}

	return nil
}

// GetAccess читает действующие назначения отчёта и варианты выбора.
func (r *ReportReader) GetAccess(
	ctx context.Context,
	id uuid.UUID,
) (ObjectAccess, error) {
	row, err := r.q.GetReportAccess(
		ctx,
		sqlcgen.GetReportAccessParams{
			ID:    accessUUID(id),
			Actor: accessActor(ctx),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ObjectAccess{}, models.ErrNotFound
	}

	if err != nil {
		return ObjectAccess{}, fmt.Errorf("read report access: %w", err)
	}

	if err := checkReportActions(
		row.Mask,
		row.Active,
		row.Archived,
		!row.IsManager,
	); err != nil {
		return ObjectAccess{}, err
	}

	if row.Archived {
		return ObjectAccess{}, ErrReportArchived
	}

	return accessOptions(
		ctx,
		r.q,
		ObjectAccess{
			OwnerID:  row.OwnerID.Bytes,
			Owner:    objectRights(row.OwnerMask),
			Groups:   objectRights(row.GroupMask),
			Everyone: objectRights(row.EveryoneMask),
			Revision: row.Revision,
		},
		row.CreatorID,
		row.GroupIds,
	)
}

// SetAccess полностью заменяет назначения отчёта без новой версии DSL.
func (w *ReportWriter) SetAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ObjectAssignments,
) error {
	reportID := accessUUID(id)

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		actor, err := auth.MutationPrincipal(ctx, q)
		if err != nil {
			return err
		}

		if !auth.HasPerm(actor, auth.PermReportsWrite) {
			return auth.ErrPermissionDenied
		}

		ids := input.groupIDs()

		locked, err := q.LockAccessGroupIDs(ctx, ids)
		if err != nil {
			return fmt.Errorf("lock report access groups: %w", err)
		}

		current, err := lockReportRevision(ctx, q, reportID, revision, true)
		if err != nil {
			return err
		}

		if current.Archived {
			return ErrReportArchived
		}

		masks, err := input.masks(ctx, q, len(locked))
		if err != nil {
			return err
		}

		if masks.EveryoneMask&^current.EveryoneMask != 0 &&
			!auth.HasPerm(actor, auth.PermPublishReports) {
			return auth.ErrPermissionDenied
		}

		if err := q.UpdateReportAccess(ctx, sqlcgen.UpdateReportAccessParams{
			ID:             reportID,
			OwnerID:        masks.OwnerID,
			OwnerMask:      masks.OwnerMask,
			GroupMask:      masks.GroupMask,
			EveryoneMask:   masks.EveryoneMask,
			UpdatedByID:    accessUUID(actor.AccountID),
			UpdatedByLogin: actor.Login,
		}); err != nil {
			return fmt.Errorf("update report access: %w", err)
		}

		if err := q.ReplaceReportAccessGroups(
			ctx,
			sqlcgen.ReplaceReportAccessGroupsParams{
				ReportID: reportID,
				Ids:      ids,
			},
		); err != nil {
			return fmt.Errorf("replace report access groups: %w", err)
		}

		return audit.Write(
			ctx,
			q,
			audit.Event{
				Action:     reportAccessAction,
				ObjectType: reportObjectType,
				ObjectKey:  id.String(),
				Result:     audit.ResultSuccess,
				Details:    input.auditDetails(current.OwnerID, revision+1),
			},
		)
	})
	if err != nil {
		return w.auditFailure(ctx, reportAccessAction, id.String(), err)
	}

	return nil
}
