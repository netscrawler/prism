package service

import (
	"context"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// EnqueuePreview принимает DSL без привязки к сохранённому отчёту.
func (a *RunAdmission) EnqueuePreview(
	ctx context.Context, key string, request runqueue.RunRequest,
) (uuid.UUID, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return uuid.Nil, auth.ErrInvalidCredentials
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
	report, validation, err := store.ValidateReportDSL(request.DSL)
	if err != nil {
		return uuid.Nil, err
	}

	if validation.Valid {
		_, validation, err = store.ValidateReportReferences(ctx, q, report)
		if err != nil {
			return uuid.Nil, err
		}
	}

	if !validation.Valid {
		for i := range validation.Fields {
			validation.Fields[i].Path = "/dsl" + validation.Fields[i].Path
		}

		return uuid.Nil, &store.RunValidationError{
			Fields: validation.Fields, Truncated: validation.Truncated,
		}
	}

	snapshot, err := a.snapshots.Build(
		ctx,
		q,
		sqlcgen.Report{Dsl: request.DSL},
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
