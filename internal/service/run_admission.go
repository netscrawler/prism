package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/params"
	"support_bot/internal/runqueue"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// ErrRunRequiresParameters означает, что боту недоступен ввод обязательных параметров.
var ErrRunRequiresParameters = errors.New("report requires request parameters")

// RunAdmission принимает запуск бота и сохраняет запись до подтверждения.
type RunAdmission struct {
	pool     db.TxBeginner
	queue    *runqueue.Queue
	executor *runqueue.Executor
}

// NewRunAdmission связывает вход бота с очередью PostgreSQL.
func NewRunAdmission(
	pool db.TxBeginner,
	queue *runqueue.Queue,
	executor *runqueue.Executor,
) *RunAdmission {
	return &RunAdmission{pool: pool, queue: queue, executor: executor}
}

// EnqueueBot проверяет актуальные права и записывает параметры запуска в одной транзакции.
func (a *RunAdmission) EnqueueBot(
	ctx context.Context,
	name string,
	kind models.RunKind,
	snapshot runqueue.BotSnapshot,
) error {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return auth.ErrInvalidCredentials
	}

	if !a.executor.Ready() {
		return runqueue.ErrExecutorUnavailable
	}

	author := pgtype.UUID{Bytes: principal.AccountID, Valid: true}

	return db.ExecTx(ctx, a.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		switch kind {
		case models.RunKindManual:
		case models.RunKindLK, models.RunKindTest:
			if snapshot.ChatID == nil {
				return auth.ErrInvalidCredentials
			}

			account, err := q.GetAccountByTelegramID(ctx, *snapshot.ChatID)
			if errors.Is(err, pgx.ErrNoRows) ||
				err == nil && account.ID != author {
				return auth.ErrInvalidCredentials
			}

			if err != nil {
				return err
			}

		default:
			return models.ErrNotFound
		}

		row, err := q.LockRunReportByName(ctx, name)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return models.ErrNotFound
		case err != nil:
			return err
		case row.Archived, !row.Active && kind != models.RunKindTest:
			return models.ErrNotFound
		}

		definition, err := dsl.Parse(row.Dsl)
		if err != nil {
			return fmt.Errorf("read report DSL: %w", err)
		}

		if params.RequiresRequest(definition.Parameters) {
			return ErrRunRequiresParameters
		}

		raw, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}

		if !a.executor.Ready() {
			return runqueue.ErrExecutorUnavailable
		}

		id, err := a.queue.Enqueue(ctx, q, sqlcgen.Run{
			Kind: string(
				kind,
			),
			ReportID:       row.ID,
			ReportName:     &name,
			ReportRevision: &row.Revision,
			AuthorID:       author,
			AuthorLogin:    &principal.Login,
			Snapshot:       raw,
		})
		if err != nil {
			return err
		}

		return audit.Write(ctx, q, audit.Event{
			Action:     "run.create",
			ObjectType: "run",
			ObjectKey:  id.String(),
			Result:     audit.ResultSuccess,
		})
	})
}
