package auth

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// UnlinkTelegram удаляет привязку и код текущей учётки под блокировкой сессии.
func (s *Sessions) UnlinkTelegram(
	ctx context.Context,
	accountID, sessionID uuid.UUID,
) error {
	accID := pgtype.UUID{Bytes: accountID, Valid: true}

	return store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, err := s.lockTelegramLinkSession(
			ctx,
			q,
			accID,
			sessionID,
		); err != nil {
			return err
		}

		return unlinkTelegram(ctx, q, accID)
	})
}

// AdminUnlinkTelegram удаляет привязку и код целевой учётки с проверкой ревизии.
func (s *Sessions) AdminUnlinkTelegram(
	ctx context.Context,
	actor Principal,
	accountID uuid.UUID,
	expectedRevision int64,
) error {
	accID := pgtype.UUID{Bytes: accountID, Valid: true}
	actorID := pgtype.UUID{Bytes: actor.AccountID, Valid: true}

	err := store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		accounts, err := q.LockTelegramLinkAccounts(
			ctx,
			sqlcgen.LockTelegramLinkAccountsParams{
				ActorID: actorID, TargetID: accID,
			},
		)
		if err != nil {
			return fmt.Errorf("lock accounts for telegram unlink: %w", err)
		}

		currentActor, err := s.lockTelegramLinkSession(
			ctx,
			q,
			actorID,
			actor.SessionID,
		)
		if err != nil {
			return err
		}

		if !Allowed(currentActor.Role, PermUsersManage) {
			return ErrPermissionDenied
		}

		for _, account := range accounts {
			if account.ID != accID {
				continue
			}

			if account.Revision != expectedRevision {
				return &store.VersionConflictError{Current: account.Revision}
			}

			return unlinkTelegram(ctx, q, accID)
		}

		return models.ErrNotFound
	})
	if _, conflict := errors.AsType[*store.VersionConflictError](
		err,
	); conflict {
		s.recordTelegramLinkRejection(
			ctx,
			AuditTelegramLinkUnlink,
			audit.ResultConflict,
		)
	}

	return err
}

// unlinkTelegram вызывается под блокировкой учётки.
func unlinkTelegram(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
) error {
	changed, err := q.ClearAccountTelegramID(ctx, accID)
	if err != nil {
		return fmt.Errorf("clear account telegram id: %w", err)
	}

	codes, err := q.DeleteTelegramLinkCodes(ctx, accID)
	if err != nil {
		return fmt.Errorf("delete telegram link codes: %w", err)
	}

	cancelled, err := q.CancelQueuedTelegramDeliveries(ctx, accID)
	if err != nil {
		return fmt.Errorf("cancel queued Telegram deliveries: %w", err)
	}

	if changed == 0 && codes == 0 && cancelled == 0 {
		return nil
	}

	return audit.Write(ctx, q, audit.Event{
		Action: AuditTelegramLinkUnlink, ObjectType: objAccount,
		ObjectKey: uuid.UUID(accID.Bytes).String(), Result: audit.ResultSuccess,
	})
}
