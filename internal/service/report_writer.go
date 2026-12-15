package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/connection"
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
	maxReportCommentLength = 1000
	reportCreateAction     = "report.create"
	reportUpdateAction     = "report.update"
	reportRollbackAction   = "report.rollback"
)

// ErrReportArchived сообщает, что архивный отчёт нельзя редактировать.
var ErrReportArchived = errors.New("report is archived")

// ReportInput содержит исходный DSL и необязательный комментарий к версии.
type ReportInput struct {
	DSL     []byte
	Comment *string
}

// ReportValidationError возвращает ошибки проверки общего DSL-валидатора.
type ReportValidationError struct {
	Result dsl.ValidationResult
}

func (e *ReportValidationError) Error() string { return "report validation failed" }

// ReportWriter проверяет и сохраняет определения отчётов личного кабинета.
type ReportWriter struct {
	pool   db.TxBeginner
	source *connection.Source
	log    *slog.Logger
	runs   reportLifecycleRuns
}

// NewReportWriter создаёт сервис записи отчётов.
func NewReportWriter(
	pool db.TxBeginner,
	source *connection.Source,
	log *slog.Logger,
) *ReportWriter {
	return &ReportWriter{
		pool:   pool,
		source: source,
		log:    log,
		runs:   queueReportLifecycle{},
	}
}

// Create сохраняет выключенный отчёт с закрытым доступом и версией 1.
func (w *ReportWriter) Create(
	ctx context.Context,
	input ReportInput,
) (sqlcgen.GetLKReportRow, error) {
	var created sqlcgen.GetLKReportRow

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		var err error

		created, err = w.insert(ctx, q, input, reportCreateAction)

		return err
	})
	if err != nil {
		return sqlcgen.GetLKReportRow{}, w.auditFailure(
			ctx,
			reportCreateAction,
			"",
			err,
		)
	}

	return created, nil
}

func (w *ReportWriter) insert(
	ctx context.Context,
	q *sqlcgen.Queries,
	input ReportInput,
	action string,
) (sqlcgen.GetLKReportRow, error) {
	report, refs, err := w.checkInput(ctx, q, input, nil)
	if err != nil {
		return sqlcgen.GetLKReportRow{}, err
	}

	actor, _ := audit.ActorFrom(ctx)

	id, err := store.InsertReport(ctx, q, sqlcgen.CreateReportDSLParams{
		ID:   pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Name: report.Name,
		Dsl:  input.DSL,
		UpdatedByID: pgtype.UUID{
			Bytes: actor.ID,
			Valid: actor.ID != uuid.Nil,
		},
		UpdatedByLogin: &actor.Login,
	}, input.Comment)
	if err != nil {
		return sqlcgen.GetLKReportRow{}, err
	}

	return finishReportWrite(ctx, q, id, refs, action)
}

// Update заменяет DSL при совпадении ревизии и сохраняет новый снимок версии.
func (w *ReportWriter) Update(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ReportInput,
) (sqlcgen.GetLKReportRow, error) {
	return w.saveRevision(ctx, id, revision, input, nil)
}

// Rollback сохраняет исторический снимок как новую версию при совпадении ревизии.
func (w *ReportWriter) Rollback(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	version int32,
	comment *string,
) (sqlcgen.GetLKReportRow, error) {
	return w.saveRevision(
		ctx,
		id,
		revision,
		ReportInput{Comment: comment},
		&version,
	)
}

func (w *ReportWriter) saveRevision(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input ReportInput,
	rollbackVersion *int32,
) (sqlcgen.GetLKReportRow, error) {
	var updated sqlcgen.GetLKReportRow

	action := reportUpdateAction
	if rollbackVersion != nil {
		action = reportRollbackAction
	}

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		reportID := pgtype.UUID{Bytes: id, Valid: true}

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

		if rollbackVersion != nil {
			snapshot, versionErr := getReportVersion(
				ctx,
				q,
				reportID,
				*rollbackVersion,
			)
			if versionErr != nil {
				return versionErr
			}

			input.DSL = snapshot.Dsl
		}

		report, refs, err := w.checkInput(ctx, q, input, &current.Name)
		if err != nil {
			return err
		}

		if replaceErr := replaceReportDSL(
			ctx,
			q,
			reportID,
			input,
			report.Active,
		); replaceErr != nil {
			return replaceErr
		}

		updated, err = finishReportWrite(
			ctx,
			q,
			reportID,
			refs,
			action,
		)

		return err
	})
	if err != nil {
		return sqlcgen.GetLKReportRow{}, w.auditFailure(
			ctx,
			action,
			id.String(),
			err,
		)
	}

	return updated, nil
}

// ValidateCreate проверяет новый отчёт и его зависимости без записи.
func (w *ReportWriter) ValidateCreate(
	ctx context.Context,
	input ReportInput,
) error {
	return w.validate(ctx, input, nil)
}

// ValidateUpdate проверяет правку существующего отчёта без проверки ETag и записи.
func (w *ReportWriter) ValidateUpdate(
	ctx context.Context,
	id uuid.UUID,
	input ReportInput,
) error {
	return w.validate(ctx, input, &id)
}

func (w *ReportWriter) validate(
	ctx context.Context,
	input ReportInput,
	id *uuid.UUID,
) error {
	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		var currentName *string

		if id != nil {
			name, err := q.GetReportForValidation(
				ctx,
				pgtype.UUID{Bytes: *id, Valid: true},
			)
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrNotFound
			}

			if err != nil {
				return fmt.Errorf("get report for validation: %w", err)
			}

			currentName = &name
		}

		_, _, err := w.checkInput(ctx, q, input, currentName)

		return err
	})

	return w.auditFailure(ctx, "report.validate", "", err)
}

// AuditDenied записывает отказ прав на границе запроса без ключа отчёта.
func (w *ReportWriter) AuditDenied(ctx context.Context, action string) error {
	return w.auditFailure(ctx, action, "", auth.ErrPermissionDenied)
}

func (w *ReportWriter) auditFailure(
	ctx context.Context,
	action, objectKey string,
	cause error,
) error {
	event := audit.Event{Action: action, ObjectType: "report"}
	switch {
	case errors.Is(cause, auth.ErrPermissionDenied),
		errors.Is(cause, auth.ErrInvalidCredentials),
		errors.Is(cause, auth.ErrPasswordChangeRequired):
		event.Result = audit.ResultDenied
	default:
		if _, conflict := errors.AsType[*store.VersionConflictError](
			cause,
		); !conflict &&
			!errors.Is(cause, models.ErrAlreadyExist) &&
			!errors.Is(cause, ErrReportArchived) &&
			!errors.Is(cause, ErrReportNotArchived) &&
			!errors.Is(cause, ErrReportRunInProgress) {
			return cause
		}

		event.Result = audit.ResultConflict
		event.ObjectKey = objectKey
	}

	return audit.WriteStandalone(ctx, w.pool, w.log, event, cause)
}

func (w *ReportWriter) checkInput(
	ctx context.Context,
	q *sqlcgen.Queries,
	input ReportInput,
	currentName *string,
) (dsl.Report, store.ReportReferences, error) {
	report, result, err := store.ValidateReportDSL(input.DSL)
	if err != nil {
		return report, store.ReportReferences{}, err
	}

	if !result.Valid {
		return report, store.ReportReferences{}, &ReportValidationError{
			Result: result,
		}
	}

	if validationErr := checkReportInput(
		report,
		input.Comment,
		currentName,
	); validationErr != nil {
		return report, store.ReportReferences{}, validationErr
	}

	refs, result, err := store.ValidateReportReferences(
		ctx,
		q,
		report,
		w.source,
	)
	if err == nil && !result.Valid {
		err = &ReportValidationError{Result: result}
	}

	return report, refs, err
}

func checkReportInput(report dsl.Report, comment, currentName *string) error {
	var fields []dsl.FieldError

	if currentName == nil && report.Active {
		fields = append(fields, dsl.FieldError{
			Path: "/active", Code: "initially_inactive_required",
			Message: "Новый отчёт должен быть выключен.",
		})
	}

	if currentName != nil && report.Name != *currentName {
		fields = append(fields, dsl.FieldError{
			Path: "/name", Code: "immutable",
			Message: "Имя отчёта нельзя изменить.",
		})
	}

	if comment != nil &&
		(!utf8.ValidString(*comment) || strings.ContainsRune(*comment, 0) ||
			utf8.RuneCountInString(*comment) > maxReportCommentLength) {
		fields = append(fields, dsl.FieldError{
			Path:    "/comment",
			Code:    "invalid_comment",
			Message: "Комментарий должен содержать не более 1000 символов и не может содержать NUL.",
		})
	}

	if len(fields) != 0 {
		return &ReportValidationError{Result: dsl.NewValidationResult(fields)}
	}

	return nil
}

func replaceReportDSL(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	input ReportInput,
	active bool,
) error {
	actor, _ := audit.ActorFrom(ctx)
	if err := q.UpdateReportDSL(ctx, sqlcgen.UpdateReportDSLParams{
		ID:     id,
		Dsl:    input.DSL,
		Active: active,
		UpdatedByID: pgtype.UUID{
			Bytes: actor.ID,
			Valid: actor.ID != uuid.Nil,
		},
		UpdatedByLogin: actor.Login,
	}); err != nil {
		return fmt.Errorf("update report: %w", err)
	}

	if err := q.AppendReportVersion(ctx, sqlcgen.AppendReportVersionParams{
		ReportID: id, Comment: input.Comment,
	}); err != nil {
		return fmt.Errorf("append report version: %w", err)
	}

	return nil
}

func finishReportWrite(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	refs store.ReportReferences,
	action string,
) (sqlcgen.GetLKReportRow, error) {
	if err := q.ReplaceReportRecipients(
		ctx,
		sqlcgen.ReplaceReportRecipientsParams{
			ReportID: id, Ids: refs.RecipientIDs,
		},
	); err != nil {
		return sqlcgen.GetLKReportRow{}, fmt.Errorf(
			"replace report recipients: %w",
			err,
		)
	}

	if err := q.ReplaceReportCrons(ctx, sqlcgen.ReplaceReportCronsParams{
		ReportID: id, Ids: refs.CronIDs,
	}); err != nil {
		return sqlcgen.GetLKReportRow{}, fmt.Errorf(
			"replace report crons: %w",
			err,
		)
	}

	return finishReportMutation(ctx, q, id, action)
}

func finishReportMutation(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	action string,
) (sqlcgen.GetLKReportRow, error) {
	if _, err := auditReportMutation(ctx, q, id, action); err != nil {
		return sqlcgen.GetLKReportRow{}, err
	}

	principal, _ := auth.PrincipalFrom(ctx)

	return q.GetLKReport(ctx, sqlcgen.GetLKReportParams{
		ID:         id,
		Privileged: true,
		AccountID:  pgtype.UUID{Bytes: principal.AccountID, Valid: true},
	})
}

func auditReportMutation(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	action string,
) (models.SchedulerStatus, error) {
	status, err := db.BumpSchedulerRevision(ctx, q)
	if err != nil {
		return status, err
	}

	return status, audit.Write(ctx, q, audit.Event{
		Action:     action,
		ObjectType: "report",
		ObjectKey:  uuid.UUID(id.Bytes).String(),
		Result:     audit.ResultSuccess,
	})
}
