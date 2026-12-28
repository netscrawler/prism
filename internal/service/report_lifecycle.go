package service

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/store"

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
) (sqlcgen.GetReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var archived sqlcgen.GetReportRow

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

		if clearErr := store.ReplaceDatasetSources(
			ctx,
			q,
			"report",
			id,
			nil,
		); clearErr != nil {
			return fmt.Errorf("clear report datasets: %w", clearErr)
		}

		if saveErr := setReportArchived(
			ctx,
			q,
			reportID,
			current.Dsl,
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
		return sqlcgen.GetReportRow{}, w.auditFailure(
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
) (sqlcgen.GetReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	ctx = reportSourceContext(ctx, id, false)

	var restored sqlcgen.GetReportRow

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
		return sqlcgen.GetReportRow{}, w.auditFailure(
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
	replacements map[string]string,
) (sqlcgen.GetReportRow, error) {
	reportID := pgtype.UUID{Bytes: id, Valid: true}

	var copied sqlcgen.GetReportRow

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

		raw, err := setReportField(current.Dsl, "active", false)
		if err != nil {
			return err
		}

		raw, err = setReportField(raw, "name", name)
		if err != nil {
			return err
		}

		raw, err = copyConnections(raw, replacements)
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
		return sqlcgen.GetReportRow{}, w.auditFailure(
			ctx,
			reportCopyAction,
			id.String(),
			err,
		)
	}

	return copied, nil
}

// Меняем только ссылки узлов. Обычная проверка при вставке проверит вид и право использования.
func copyConnections(
	raw []byte,
	replacements map[string]string,
) ([]byte, error) {
	var doc struct {
		Nodes []jsontext.Value `json:"nodes"`
	}

	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	used := make(map[string]bool)
	invalid := func() error {
		return &ReportValidationError{
			Result: dsl.NewValidationResult([]dsl.FieldError{
				{
					Path:    "/connection_replacements",
					Code:    "invalid_replacement",
					Message: "Выберите доступную замену для каждого подключения отчёта.",
				},
			}),
		}
	}

	for i, data := range doc.Nodes {
		var node struct {
			Connection string `json:"connection"`
		}

		if err := json.Unmarshal(data, &node); err != nil {
			return nil, err
		}

		if !connection.IsLocal(node.Connection) {
			continue
		}

		name := replacements[node.Connection]
		if name == "" || connection.IsLocal(name) {
			return nil, invalid()
		}

		used[node.Connection] = true

		updated, err := setReportField(data, "connection", name)
		if err != nil {
			return nil, err
		}

		doc.Nodes[i] = updated
	}

	if len(used) != len(replacements) {
		return nil, invalid()
	}

	if len(used) == 0 {
		return raw, nil
	}

	return setReportField(raw, "nodes", doc.Nodes)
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

	return lockReportRevision(ctx, q, id, revision, false)
}

func lockReportRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
	revision int64, manage bool,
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

	if _, err := checkReportPolicy(ctx, q, id, manage); err != nil {
		return current, err
	}

	if current.Revision != revision {
		return current, &models.VersionConflictError{Current: current.Revision}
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
	raw, err := setReportField(raw, "active", false)
	if err != nil {
		return err
	}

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

// Меняем только верхний уровень, сохраняя исходные байты x-ui и точность чисел.
func setReportField(raw []byte, key string, fieldValue any) ([]byte, error) {
	value, err := json.Marshal(fieldValue)
	if err != nil {
		return nil, fmt.Errorf("encode report field: %w", err)
	}

	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	if token, err := dec.ReadToken(); err != nil || token.Kind() != '{' {
		return nil, errors.New("report DSL must be a JSON object")
	}

	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, fmt.Errorf("read report key: %w", err)
		}

		match := name.String() == key

		field, err := dec.ReadValue()
		if err != nil {
			return nil, fmt.Errorf("read report field: %w", err)
		}

		if match {
			if bytes.Equal(field, value) {
				return raw, nil
			}

			end := int(dec.InputOffset())

			return slices.Concat(raw[:end-len(field)], value, raw[end:]), nil
		}
	}

	if key == "active" && fieldValue == false {
		return raw, nil
	}

	end := int(dec.InputOffset())
	prefix := ","

	if _, n := dec.StackIndex(1); n == 0 {
		prefix = ""
	}

	field := fmt.Appendf(nil, "%s%q:%s", prefix, key, value)

	return slices.Concat(raw[:end], field, raw[end:]), nil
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
