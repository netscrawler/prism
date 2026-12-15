package service

import (
	"context"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// SetAccess полностью заменяет аудиторию отчёта без новой версии DSL.
func (w *ReportWriter) SetAccess(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	all bool,
	groups []uuid.UUID,
) (sqlcgen.GetLKReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var updated sqlcgen.GetLKReportRow

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		groupIDs := make([]pgtype.UUID, len(groups))
		for i, group := range groups {
			groupIDs[i] = pgtype.UUID{Bytes: group, Valid: true}
		}

		lockedGroups, err := q.LockAccessGroupIDs(ctx, groupIDs)
		if err != nil {
			return fmt.Errorf("lock report access groups: %w", err)
		}

		current, err := lockReportRevision(ctx, q, reportID, revision)
		if err != nil {
			return err
		}

		if current.Archived {
			return ErrReportArchived
		}

		if all && !current.AllAccess {
			if permErr := auth.CheckMutationPermission(
				ctx,
				q,
				auth.PermPublishReports,
			); permErr != nil {
				return permErr
			}
		}

		if len(lockedGroups) != len(groupIDs) {
			return &ReportValidationError{
				Result: dsl.NewValidationResult([]dsl.FieldError{
					{
						Path:    "/groups",
						Code:    "invalid_groups",
						Message: "Укажите существующие группы без повторов.",
					},
				}),
			}
		}

		actor, _ := audit.ActorFrom(ctx)
		if writeErr := q.UpdateReportAccess(
			ctx,
			sqlcgen.UpdateReportAccessParams{
				ID:        reportID,
				AllAccess: all,
				UpdatedByID: pgtype.UUID{
					Bytes: actor.ID,
					Valid: actor.ID != uuid.Nil,
				},
				UpdatedByLogin: actor.Login,
			},
		); writeErr != nil {
			return fmt.Errorf("update report access: %w", writeErr)
		}

		if replaceErr := q.ReplaceReportAccessGroups(
			ctx,
			sqlcgen.ReplaceReportAccessGroupsParams{
				ReportID: reportID, Ids: groupIDs,
			},
		); replaceErr != nil {
			return fmt.Errorf("replace report access groups: %w", replaceErr)
		}

		updated, err = finishReportMutation(
			ctx,
			q,
			reportID,
			reportAccessAction,
		)

		return err
	})
	if err != nil {
		return sqlcgen.GetLKReportRow{}, w.auditFailure(
			ctx,
			reportAccessAction,
			id.String(),
			err,
		)
	}

	return updated, nil
}
