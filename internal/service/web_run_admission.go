package service

import (
	"context"
	"errors"
	"time"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/runqueue"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	runChannelWeb = "web"
	runModeManual = "manual"
	runModeTest   = "test"
	runFile       = "file"
	runEmail      = "email"
	runTelegram   = "telegram"
)

var (
	ErrRunEmailUnavailable = errors.New("email unavailable")
	ErrRunRecipientChanged = errors.New("recipient changed")
	// ErrRunConfirmationRequired означает, что ручной запуск не подтверждён.
	ErrRunConfirmationRequired = errors.New("manual run requires confirmation")
	// ErrRunReportInactive означает, что для выключенного отчёта доступен только test.
	ErrRunReportInactive = errors.New("report is inactive")
	// ErrRunTelegramNotLinked означает, что у автора нет личной привязки Telegram.
	ErrRunTelegramNotLinked = errors.New("telegram is not linked")
)

func checkWebRunMode(access runAccess, mode string) error {
	if (mode == runModeManual || mode == runModeTest) &&
		!auth.HasPerm(access.account, auth.PermReportsWrite) {
		return auth.ErrPermissionDenied
	}

	if access.report.Archived {
		return ErrReportArchived
	}

	if !access.report.Active && mode != runModeTest {
		return ErrRunReportInactive
	}

	return nil
}

// DeliveryVersion повторяет проверку прав ручного запуска под блокировкой отчёта.
func (a *RunAdmission) DeliveryVersion(
	ctx context.Context,
	id uuid.UUID,
) (store.DeliverySummary, error) {
	var version store.DeliverySummary

	err := db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		access, err := lockRunAccountAndReport(ctx, q, id)
		if err != nil {
			return err
		}

		if modeErr := checkWebRunMode(access, runModeManual); modeErr != nil {
			return modeErr
		}

		version, err = a.snapshots.DeliveryVersion(ctx, q, access.report)

		return err
	})

	return version, err
}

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

	if len(request.DSL) > 0 {
		scope := connection.ScopeFrom(ctx)
		if scope.ReportID != uuid.Nil && scope.ReportID != request.ReportID {
			return uuid.Nil, models.ErrNotFound
		}

		ctx = reportSourceContext(ctx, request.ReportID, true)
		request.DraftID = scope.DraftID

		if err := touchReportDraft(ctx, a.pool); err != nil {
			return uuid.Nil, err
		}
	}

	author := pgtype.UUID{Bytes: p.AccountID, Valid: true}

	id, err := a.queue.AcceptIdempotent(
		ctx,
		p.AccountID,
		key,
		request,
		func(ctx context.Context, q *sqlcgen.Queries) error {
			if request.Mode == runModeTest && request.ReportID == uuid.Nil &&
				len(request.DSL) > 0 {
				return auth.CheckMutationPermission(
					ctx,
					q,
					auth.PermReportsWrite,
				)
			}

			// Как при смене бота, блокируем настройки раньше аккаунта и чатов.
			if request.Mode == runModeManual {
				if err := q.LockManualDeliverySettings(ctx); err != nil {
					return err
				}
			}

			access, err := lockRunAccountAndReport(ctx, q, request.ReportID)
			if err != nil {
				return err
			}

			if len(request.DSL) > 0 && access.mask&5 != 5 {
				return auth.ErrPermissionDenied
			}

			row = access.report

			if modeErr := checkWebRunMode(
				access,
				request.Mode,
			); modeErr != nil {
				return modeErr
			}

			if isTestTelegram(request) {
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

	return id, a.auditRejection(ctx, err, request.Mode)
}

func isTestTelegram(request runqueue.RunRequest) bool {
	return request.Mode == runModeTest && request.Destination != nil &&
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

	draft := len(request.DSL) > 0
	if draft {
		if kind != models.RunKindTest || isTestTelegram(request) ||
			request.Scope != "" {
			return uuid.Nil, models.ErrNotFound
		}

		if err := validateRunDSL(ctx, q, request, &row); err != nil {
			return uuid.Nil, err
		}
	}

	options := store.RunSnapshotOptions{
		Draft:        draft,
		Channel:      runChannelWeb,
		Base:         time.Now(),
		Period:       request.Period,
		Params:       request.Params,
		TelegramChat: chatID,
		ExportNodes:  request.ExportNodes,
		FileOnly: request.Mode == runFile ||
			kind == models.RunKindTest && chatID == nil,
		RequireTarget:   kind == models.RunKindManual,
		DeliveryVersion: request.DeliveryVersion,
	}

	if request.Mode == runEmail || request.Mode == runTelegram {
		if err := setPersonalRecipient(
			ctx,
			q,
			author,
			request,
			&options,
		); err != nil {
			return uuid.Nil, err
		}
	}

	return a.enqueue(ctx, q, row, kind, author, login, options)
}

func setPersonalRecipient(
	ctx context.Context,
	q *sqlcgen.Queries,
	author pgtype.UUID,
	request runqueue.RunRequest,
	options *store.RunSnapshotOptions,
) error {
	recipient, err := auth.ReadPersonalRecipient(ctx, q, author)
	if err != nil {
		return err
	}

	version := recipient.Versions.Email
	if request.Mode == runTelegram {
		if recipient.ChatID == nil {
			return ErrRunTelegramNotLinked
		}

		options.TelegramChat = recipient.ChatID
		version = recipient.Versions.Telegram
	} else {
		if recipient.Address == "" {
			return ErrRunEmailUnavailable
		}

		options.Email = recipient.Address
	}

	if version == nil {
		return store.ErrRunDeliveryUnavailable
	}

	if *version != request.RecipientVersion {
		return ErrRunRecipientChanged
	}

	options.RecipientVersion = *version

	return nil
}

func webRunKind(request runqueue.RunRequest) (models.RunKind, error) {
	switch {
	case request.Mode == runModeManual && (!request.Confirm || request.DeliveryVersion == ""):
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
	case request.Mode == runFile,
		request.Mode == runTelegram,
		request.Mode == runEmail:
		return models.RunKindWeb, nil
	default:
		return "", models.ErrNotFound
	}
}
