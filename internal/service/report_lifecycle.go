package service

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	reportArchiveAction = "report.archive"
	reportRestoreAction = "report.restore"
	reportDeleteAction  = "report.delete"
	reportCopyAction    = "report.copy"
	reportAccessAction  = "report.access"
)

var (
	// ErrReportNotArchived означает, что операция допустима только из архива.
	ErrReportNotArchived = errors.New("report is not archived")
	// ErrReportRunInProgress означает, что у отчёта есть незавершённый запуск.
	ErrReportRunInProgress = errors.New("report run is in progress")
)

// reportLifecycleRuns работает в транзакции под блокировкой строки отчёта.
type reportLifecycleRuns interface {
	CancelPending(context.Context, *sqlcgen.Queries, pgtype.UUID) error
	HasUnfinished(context.Context, *sqlcgen.Queries, pgtype.UUID) (bool, error)
}

// Archive выключает отчёт и отзывает его публичные ссылки.
func (w *ReportWriter) Archive(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) (sqlcgen.GetLKReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var archived sqlcgen.GetLKReportRow

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		current, err := lockReportMutation(
			ctx,
			q,
			reportID,
			revision,
			auth.PermReportsWrite,
		)
		if err != nil {
			return err
		}

		if current.Archived {
			return ErrReportArchived
		}

		raw := current.Dsl
		if current.Active {
			raw, err = inactiveReportDSL(raw, nil)
			if err != nil {
				return err
			}
		}

		if saveErr := setReportArchived(
			ctx,
			q,
			reportID,
			raw,
			true,
		); saveErr != nil {
			return saveErr
		}

		if current.Active {
			if versionErr := q.AppendReportVersion(
				ctx,
				sqlcgen.AppendReportVersionParams{ReportID: reportID},
			); versionErr != nil {
				return fmt.Errorf("append archive version: %w", versionErr)
			}
		}

		if revokeErr := q.RevokeReportPublicLinks(
			ctx,
			reportID,
		); revokeErr != nil {
			return fmt.Errorf("revoke public links: %w", revokeErr)
		}

		archived, err = finishReportMutation(
			ctx,
			q,
			reportID,
			reportArchiveAction,
		)
		if err != nil {
			return err
		}

		if w.runs != nil {
			if cancelErr := w.runs.CancelPending(
				ctx,
				q,
				reportID,
			); cancelErr != nil {
				return fmt.Errorf("cancel pending report runs: %w", cancelErr)
			}
		}

		return nil
	})
	if err != nil {
		return sqlcgen.GetLKReportRow{}, w.auditFailure(
			ctx,
			reportArchiveAction,
			id.String(),
			err,
		)
	}

	return archived, nil
}

// Restore проверяет DSL и возвращает отчёт из архива в выключенном состоянии.
func (w *ReportWriter) Restore(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) (sqlcgen.GetLKReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var restored sqlcgen.GetLKReportRow

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		current, err := lockReportMutation(
			ctx,
			q,
			reportID,
			revision,
			auth.PermReportsManage,
		)
		if err != nil {
			return err
		}

		if !current.Archived {
			return ErrReportNotArchived
		}

		_, refs, err := w.checkInput(
			ctx,
			q,
			ReportInput{DSL: current.Dsl},
			&current.Name,
		)
		if err != nil {
			return err
		}

		if saveErr := setReportArchived(
			ctx,
			q,
			reportID,
			current.Dsl,
			false,
		); saveErr != nil {
			return saveErr
		}

		restored, err = finishReportWrite(
			ctx,
			q,
			reportID,
			refs,
			reportRestoreAction,
		)

		return err
	})
	if err != nil {
		return sqlcgen.GetLKReportRow{}, w.auditFailure(
			ctx,
			reportRestoreAction,
			id.String(),
			err,
		)
	}

	return restored, nil
}

// Delete окончательно удаляет архивный отчёт по его текущей ревизии.
func (w *ReportWriter) Delete(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	confirm bool,
) (models.SchedulerStatus, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var status models.SchedulerStatus

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		current, err := lockReportMutation(
			ctx,
			q,
			reportID,
			revision,
			auth.PermReportsManage,
		)
		if err != nil {
			return err
		}

		if !current.Archived {
			return ErrReportNotArchived
		}

		if !confirm {
			return &ReportValidationError{
				Result: dsl.NewValidationResult([]dsl.FieldError{
					{
						Path:    "/confirm",
						Code:    "confirmation_required",
						Message: "Подтвердите окончательное удаление отчёта.",
					},
				}),
			}
		}

		if w.runs != nil {
			unfinished, checkErr := w.runs.HasUnfinished(ctx, q, reportID)
			if checkErr != nil {
				return fmt.Errorf("check unfinished report runs: %w", checkErr)
			}

			if unfinished {
				return ErrReportRunInProgress
			}
		}

		if deleteErr := q.DeleteArchivedReport(
			ctx,
			reportID,
		); deleteErr != nil {
			return fmt.Errorf("delete archived report: %w", deleteErr)
		}

		status, err = auditReportMutation(ctx, q, reportID, reportDeleteAction)

		return err
	})
	if err != nil {
		return models.SchedulerStatus{}, w.auditFailure(
			ctx,
			reportDeleteAction,
			id.String(),
			err,
		)
	}

	return status, nil
}

// Copy сохраняет выключенную закрытую копию выбранной ревизии отчёта.
func (w *ReportWriter) Copy(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	name string,
	comment *string,
) (sqlcgen.GetLKReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var copied sqlcgen.GetLKReportRow

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		current, err := lockReportMutation(
			ctx,
			q,
			reportID,
			revision,
			auth.PermReportsWrite,
		)
		if err != nil {
			return err
		}

		raw, err := inactiveReportDSL(current.Dsl, &name)
		if err != nil {
			return err
		}

		copied, err = w.insert(
			ctx,
			q,
			ReportInput{DSL: raw, Comment: comment},
			reportCopyAction,
		)

		return err
	})
	if err != nil {
		return sqlcgen.GetLKReportRow{}, w.auditFailure(
			ctx,
			reportCopyAction,
			id.String(),
			err,
		)
	}

	return copied, nil
}

func lockReportMutation(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	revision int64,
	perm auth.Perm,
) (sqlcgen.LockReportForWriteRow, error) {
	if err := auth.CheckMutationPermission(ctx, q, perm); err != nil {
		return sqlcgen.LockReportForWriteRow{}, err
	}

	return lockReportRevision(ctx, q, id, revision)
}

func lockReportRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	revision int64,
) (sqlcgen.LockReportForWriteRow, error) {
	current, err := q.LockReportForWrite(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return current, models.ErrNotFound
	}

	if err != nil {
		return current, fmt.Errorf(
			"lock report for mutation: %w",
			err,
		)
	}

	if current.Revision != revision {
		return current, &store.VersionConflictError{Current: current.Revision}
	}

	return current, nil
}

func setReportArchived(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	raw []byte,
	archived bool,
) error {
	actor, _ := audit.ActorFrom(ctx)
	if err := q.SetReportArchived(ctx, sqlcgen.SetReportArchivedParams{
		ID:       id,
		Archived: archived,
		Dsl:      raw,
		UpdatedByID: pgtype.UUID{
			Bytes: actor.ID,
			Valid: actor.ID != uuid.Nil,
		},
		UpdatedByLogin: actor.Login,
	}); err != nil {
		return fmt.Errorf("set report archive state: %w", err)
	}

	return nil
}

func inactiveReportDSL(raw []byte, name *string) ([]byte, error) {
	var fields map[string]jsontext.Value

	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("decode report fields: %w", err)
	}

	if fields == nil {
		return nil, errors.New("report DSL must be a JSON object")
	}

	fields["active"] = jsontext.Value("false")

	if name != nil {
		encoded, err := json.Marshal(*name)
		if err != nil {
			return nil, fmt.Errorf("encode report name: %w", err)
		}

		fields["name"] = encoded
	}

	return json.Marshal(fields, json.Deterministic(true))
}

type queueReportLifecycle struct{}

func (queueReportLifecycle) CancelPending(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID pgtype.UUID,
) error {
	return q.CancelQueuedReportRuns(ctx, reportID)
}

func (queueReportLifecycle) HasUnfinished(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID pgtype.UUID,
) (bool, error) {
	return q.ReportHasUnfinishedRuns(ctx, reportID)
}
