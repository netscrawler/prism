package service

import (
	"context"
	"errors"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	runChannelWeb = "web"
	runModeManual = "manual"
	runModeTest   = "test"
	runFile       = "file"
	runTelegram   = "telegram"
)

var (
	// ErrRunConfirmationRequired означает, что ручной запуск не подтверждён.
	ErrRunConfirmationRequired = errors.New("manual run requires confirmation")
	// ErrRunReportInactive означает, что для выключенного отчёта доступен только test.
	ErrRunReportInactive = errors.New("report is inactive")
	// ErrRunTelegramNotLinked означает, что у автора нет личной привязки Telegram.
	ErrRunTelegramNotLinked = errors.New("telegram is not linked")
)

// EnqueueWeb проверяет права повторного запроса и атомарно принимает новый запуск ЛК.
func (a *RunAdmission) EnqueueWeb(
	ctx context.Context,
	key string,
	request runqueue.RunRequest,
) (uuid.UUID, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return uuid.Nil, auth.ErrInvalidCredentials
	}

	var (
		row    sqlcgen.Report
		chatID *int64
	)

	author := pgtype.UUID{Bytes: p.AccountID, Valid: true}

	id, err := a.queue.AcceptIdempotent(
		ctx,
		p.AccountID,
		key,
		request,
		func(ctx context.Context, q *sqlcgen.Queries) error {
			account, err := auth.MutationPrincipal(ctx, q)
			if err != nil {
				return err
			}

			visible, err := q.LockVisibleReportForRun(
				ctx,
				sqlcgen.LockVisibleReportForRunParams{
					ReportID: pgtype.UUID{
						Bytes: request.ReportID,
						Valid: true,
					},
					Privileged: auth.IsEditorOrAdmin(
						account,
					),
					AccountID: author,
				},
			)
			if errors.Is(err, pgx.ErrNoRows) {
				return models.ErrNotFound
			}

			if err != nil {
				return err
			}

			row = visible.Report

			if (request.Mode == runModeManual || request.Mode == runModeTest) &&
				!auth.HasPerm(account, auth.PermReportsWrite) {
				return auth.ErrPermissionDenied
			}

			if row.Archived {
				return ErrReportArchived
			}

			if !row.Active && request.Mode != runModeTest {
				return ErrRunReportInactive
			}

			if needsRunTelegram(request) {
				chatID, err = q.GetRunTelegramID(ctx, author)
				if err != nil {
					return err
				}

				if chatID == nil {
					return ErrRunTelegramNotLinked
				}
			}

			return nil
		},
		func(ctx context.Context, q *sqlcgen.Queries, normalized runqueue.RunRequest) (uuid.UUID, error) {
			return a.acceptWeb(ctx, q, row, normalized, author, p.Login, chatID)
		},
	)

	return id, a.auditRejection(ctx, err)
}

func needsRunTelegram(request runqueue.RunRequest) bool {
	return request.Mode == runTelegram ||
		request.Mode == runModeTest && request.Destination != nil &&
			*request.Destination == runTelegram
}

func (a *RunAdmission) acceptWeb(
	ctx context.Context,
	q *sqlcgen.Queries,
	row sqlcgen.Report,
	request runqueue.RunRequest,
	author pgtype.UUID,
	login string,
	chatID *int64,
) (uuid.UUID, error) {
	if request.ReportRevision != row.Revision {
		return uuid.Nil, &models.VersionConflictError{Current: row.Revision}
	}

	kind, err := webRunKind(request)
	if err != nil {
		return uuid.Nil, err
	}

	return a.enqueue(ctx, q, row, kind, author, login, store.RunSnapshotOptions{
		Channel:      runChannelWeb,
		Base:         time.Now(),
		Period:       request.Period,
		Params:       request.Params,
		TelegramChat: chatID,
		ExportNodes:  request.ExportNodes,
		FileOnly: request.Mode == runFile ||
			kind == models.RunKindTest && chatID == nil,
		RequireTarget: kind == models.RunKindManual,
	})
}

func webRunKind(request runqueue.RunRequest) (models.RunKind, error) {
	switch {
	case request.Mode == runModeManual && !request.Confirm:
		return "", ErrRunConfirmationRequired
	case request.Mode == runModeManual && request.ExportNodes != nil:
		return "", &store.RunValidationError{Fields: []dsl.FieldError{
			{
				Path:    "/export_nodes",
				Code:    "invalid_export_nodes",
				Message: "Manual runs use all outputs.",
			},
		}}

	case request.Destination != nil &&
		(request.Mode != runModeTest || *request.Destination != runFile && *request.Destination != runTelegram):
		return "", &store.RunValidationError{Fields: []dsl.FieldError{
			{
				Path:    "/destination",
				Code:    "invalid_destination",
				Message: "Only test accepts a file or Telegram destination.",
			},
		}}

	case request.Mode == runModeManual:
		return models.RunKindManual, nil
	case request.Mode == runModeTest:
		return models.RunKindTest, nil
	case request.Mode == runFile, request.Mode == runTelegram:
		return models.RunKindWeb, nil
	default:
		return "", models.ErrNotFound
	}
}
