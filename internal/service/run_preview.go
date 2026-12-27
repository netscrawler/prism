package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// EnqueuePreview принимает DSL и оставляет результат доступным только автору.
func (a *RunAdmission) EnqueuePreview(
	ctx context.Context, key string, request runqueue.RunRequest,
) (uuid.UUID, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return uuid.Nil, auth.ErrInvalidCredentials
	}

	scope := connection.ScopeFrom(ctx)

	ctx = reportSourceContext(ctx, scope.ReportID, true)
	request.ReportID = scope.ReportID
	request.DraftID = scope.DraftID

	if err := touchReportDraft(ctx, a.pool); err != nil {
		return uuid.Nil, err
	}

	return a.queue.AcceptIdempotent(
		ctx,
		p.AccountID,
		key,
		request,
		func(ctx context.Context, q *sqlcgen.Queries) error {
			return auth.CheckMutationPermission(ctx, q, auth.PermReportsWrite)
		},
		func(ctx context.Context, q *sqlcgen.Queries, normalized runqueue.RunRequest) (uuid.UUID, error) {
			return a.acceptPreview(ctx, q, normalized, p.AccountID, p.Login)
		},
	)
}

func (a *RunAdmission) acceptPreview(
	ctx context.Context, q *sqlcgen.Queries, request runqueue.RunRequest,
	accountID uuid.UUID, login string,
) (uuid.UUID, error) {
	// Архив и удаление должны дождаться записи снимка с локальными подключениями.
	if request.ReportID != uuid.Nil {
		id := accessUUID(request.ReportID)
		_, err := q.LockReportForRun(ctx, id)

		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, models.ErrNotFound
		}

		if err != nil {
			return uuid.Nil, err
		}

		policy, err := checkReportPolicy(ctx, q, id, false)
		if err != nil {
			return uuid.Nil, err
		}

		if policy.Archived {
			return uuid.Nil, models.ErrNotFound
		}
	}

	var row sqlcgen.Report

	if err := validateRunDSL(ctx, q, request, &row); err != nil {
		return uuid.Nil, err
	}

	snapshot, err := a.snapshots.Build(
		ctx,
		q,
		row,
		store.RunSnapshotOptions{
			Channel:     runChannelWeb,
			Base:        time.Now(),
			Period:      request.Period,
			Params:      request.Params,
			PreviewNode: request.PreviewNode,
		},
	)
	if err != nil {
		return uuid.Nil, err
	}

	if !a.ready() {
		return uuid.Nil, runqueue.ErrExecutorUnavailable
	}

	id, err := a.queue.Enqueue(ctx, q, sqlcgen.Run{
		Kind:     string(models.RunKindPreview),
		Snapshot: snapshot,
		AuthorID: pgtype.UUID{
			Bytes: accountID,
			Valid: true,
		},
		AuthorLogin: &login,
	})
	if err != nil {
		return uuid.Nil, err
	}

	return id, audit.Write(ctx, q, audit.Event{
		Action:     "preview",
		ObjectType: runObjectType,
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
	})
}

func validateRunDSL(
	ctx context.Context,
	q *sqlcgen.Queries,
	request runqueue.RunRequest,
	row *sqlcgen.Report,
) error {
	validate := store.ValidateReportDSL

	var indexes []int

	if request.Scope == "branch" {
		var selection dsl.ValidationResult

		request.DSL, indexes, selection = dsl.PreviewBranch(
			request.DSL,
			request.PreviewNode,
		)

		if !selection.Valid {
			return runDSLValidationError(selection, nil)
		}

		validate = store.ValidateBranchDSL
	}

	report, validation, err := validate(request.DSL)
	if err != nil {
		return err
	}

	if validation.Valid {
		principal, _ := auth.PrincipalFrom(ctx)

		_, validation, err = store.ValidateReportReferences(
			ctx,
			q,
			report,
			principal.AccountID,
		)
		if err != nil {
			return err
		}
	}

	if !validation.Valid {
		return runDSLValidationError(validation, indexes)
	}

	row.Dsl = request.DSL
	row.Name = report.Name

	return nil
}

func runDSLValidationError(
	validation dsl.ValidationResult,
	indexes []int,
) error {
	for i := range validation.Fields {
		field := &validation.Fields[i]
		if field.Path == "/node_id" && field.Code == "unknown_node" {
			continue
		}

		path, ok := strings.CutPrefix(field.Path, "/nodes/")
		if ok && len(indexes) > 0 {
			token, _, _ := strings.Cut(path, "/")
			n, err := strconv.Atoi(token)

			if err == nil && n >= 0 && n < len(indexes) {
				original := strconv.Itoa(indexes[n])

				field.Path = "/nodes/" + original + path[len(token):]
			}
		}

		field.Path = "/dsl" + field.Path
	}

	return &store.RunValidationError{
		Fields:    validation.Fields,
		Truncated: validation.Truncated,
	}
}
