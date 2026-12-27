package service

import (
	"context"
	"crypto/cipher"
	"errors"
	"log/slog"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	runObjectType = "run"
)

// RunAdmission принимает запуск пользователя и сохраняет запись до подтверждения.
type RunAdmission struct {
	waitCipher cipher.AEAD
	pool       db.TxBeginner
	queue      *runqueue.Queue
	ready      func() bool
	snapshots  store.RunSnapshots
	log        *slog.Logger
}

// NewRunAdmission связывает входы пользователя с очередью PostgreSQL.
func NewRunAdmission(
	pool db.TxBeginner,
	queue *runqueue.Queue,
	ready func() bool,
	snapshots store.RunSnapshots,
	log *slog.Logger,
) *RunAdmission {
	return &RunAdmission{
		waitCipher: newViewCipher(),
		pool:       pool,
		queue:      queue,
		ready:      ready,
		snapshots:  snapshots,
		log:        log,
	}
}

type runAccess struct {
	account auth.Principal
	report  sqlcgen.Report
	mask    int32
}

func lockRunAccountAndReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID uuid.UUID,
) (runAccess, error) {
	access, err := lockVisibleReport(ctx, q, reportID)
	if err == nil && access.mask&2 == 0 {
		return runAccess{}, auth.ErrPermissionDenied
	}

	return access, err
}

// Читаем права после блокировки, чтобы увидеть отзыв во время ожидания.
func lockVisibleReport(
	ctx context.Context,
	q *sqlcgen.Queries,
	reportID uuid.UUID,
) (runAccess, error) {
	account, err := auth.MutationPrincipal(ctx, q)
	if err != nil {
		return runAccess{}, err
	}

	if !auth.HasPerm(account, auth.PermReportsRead) {
		return runAccess{}, auth.ErrPermissionDenied
	}

	report, err := q.LockReportForRun(
		ctx,
		pgtype.UUID{Bytes: reportID, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return runAccess{}, models.ErrNotFound
	}

	if err != nil {
		return runAccess{}, err
	}

	policy, err := q.ReportAccessPolicy(ctx, sqlcgen.ReportAccessPolicyParams{
		ID:    report.ID,
		Actor: pgtype.UUID{Bytes: account.AccountID, Valid: true},
	})
	if err != nil {
		return runAccess{}, err
	}

	if policy.Mask&3 == 0 ||
		(!report.Active || report.Archived) && policy.Mask&5 != 5 {
		return runAccess{}, models.ErrNotFound
	}

	return runAccess{account: account, report: report, mask: policy.Mask}, nil
}

// EnqueueBot принимает запрос из личного чата с ключом, полученным из обновления Telegram.
func (a *RunAdmission) EnqueueBot(
	ctx context.Context,
	key string,
	request runqueue.RunRequest,
	telegramID int64,
) (uuid.UUID, error) {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return uuid.Nil, auth.ErrInvalidCredentials
	}

	kind := models.RunKind(request.Mode)
	permission := auth.PermReportsWrite

	switch kind {
	case models.RunKindTelegram:
		permission = auth.PermReportsRead
		// Сохраняем формат отпечатка для ключей идемпотентности, записанных до миграции.
		request.Mode = "lk"

	case models.RunKindTest:
		request.Destination = new(runTelegram)
	case models.RunKindManual:
		if !request.Confirm {
			return uuid.Nil, ErrRunConfirmationRequired
		}

	default:
		return uuid.Nil, models.ErrNotFound
	}

	author := pgtype.UUID{Bytes: principal.AccountID, Valid: true}

	var report sqlcgen.Report

	id, err := a.queue.AcceptIdempotent(
		ctx,
		principal.AccountID,
		key,
		request,
		func(ctx context.Context, q *sqlcgen.Queries) error {
			access, err := lockRunAccountAndReport(ctx, q, request.ReportID)
			if err != nil {
				return err
			}

			if !auth.HasPerm(access.account, permission) {
				return auth.ErrPermissionDenied
			}

			report = access.report
			if report.Archived ||
				(!report.Active && kind != models.RunKindTest) {
				return models.ErrNotFound
			}

			linked, err := q.GetRunTelegramID(ctx, author)
			if err != nil {
				return err
			}

			if linked == nil || *linked != telegramID {
				return auth.ErrInvalidCredentials
			}

			return nil
		},
		func(ctx context.Context, q *sqlcgen.Queries, normalized runqueue.RunRequest) (uuid.UUID, error) {
			if normalized.ReportRevision != report.Revision {
				return uuid.Nil, &models.VersionConflictError{
					Current: report.Revision,
				}
			}

			options := store.RunSnapshotOptions{
				Channel: "bot", Base: time.Now(), Period: normalized.Period,
				RequireTarget: kind == models.RunKindManual,
			}
			if kind != models.RunKindManual {
				options.TelegramChat = &telegramID
			}

			return a.enqueue(
				ctx,
				q,
				report,
				kind,
				author,
				principal.Login,
				options,
			)
		},
	)

	return id, a.auditRejection(ctx, err, "")
}

func (a *RunAdmission) auditRejection(
	ctx context.Context,
	cause error,
	mode string,
) error {
	if cause == nil {
		return nil
	}

	if _, ok := audit.ActorFrom(ctx); !ok {
		return cause
	}

	event := audit.Event{Action: "run.create", ObjectType: runObjectType}
	if mode == runEmail || mode == runTelegram {
		event.Details = map[string]any{"kind": models.RunKindWeb, "mode": mode}
	}

	_, versionConflict := errors.AsType[*models.VersionConflictError](cause)

	switch {
	case errors.Is(cause, auth.ErrInvalidCredentials),
		errors.Is(cause, auth.ErrPermissionDenied),
		errors.Is(cause, auth.ErrPasswordChangeRequired),
		errors.Is(cause, models.ErrNotFound):
		event.Result = audit.ResultDenied
	case versionConflict,
		errors.Is(cause, ErrReportArchived),
		errors.Is(cause, ErrRunReportInactive),
		errors.Is(cause, ErrRunTelegramNotLinked),
		errors.Is(cause, store.ErrRunDeliveryUnavailable),
		errors.Is(cause, store.ErrRunDeliveryChanged),
		errors.Is(cause, ErrRunEmailUnavailable),
		errors.Is(cause, ErrRunRecipientChanged),
		errors.Is(cause, runqueue.ErrIdempotencyConflict),
		errors.Is(cause, runqueue.ErrAuthorBusy),
		errors.Is(cause, runqueue.ErrBusy):
		event.Result = audit.ResultConflict
	default:
		return cause
	}

	return audit.WriteStandalone(ctx, a.pool, a.log, event, cause)
}

func (a *RunAdmission) enqueue(
	ctx context.Context,
	q *sqlcgen.Queries,
	report sqlcgen.Report,
	kind models.RunKind,
	author pgtype.UUID,
	login string,
	options store.RunSnapshotOptions,
) (uuid.UUID, error) {
	snapshot, err := a.snapshots.Build(ctx, q, report, options)
	if err != nil {
		return uuid.Nil, err
	}

	if !a.ready() {
		return uuid.Nil, runqueue.ErrExecutorUnavailable
	}

	run := sqlcgen.Run{
		Kind:        string(kind),
		ReportID:    report.ID,
		ReportName:  &report.Name,
		AuthorID:    author,
		AuthorLogin: &login,
		Snapshot:    snapshot,
	}
	if report.ID.Valid {
		run.ReportRevision = &report.Revision
	}

	id, err := a.queue.Enqueue(ctx, q, run)
	if err != nil {
		return uuid.Nil, err
	}

	var details map[string]any

	if options.RecipientVersion != "" {
		mode := runTelegram
		if options.Email != "" {
			mode = runEmail
		}

		details = map[string]any{"kind": kind, "mode": mode}
	}

	return id, audit.Write(ctx, q, audit.Event{
		Details:    details,
		Action:     "run.create",
		ObjectType: runObjectType,
		ObjectKey:  id.String(),
		Result:     audit.ResultSuccess,
	})
}
