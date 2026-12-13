package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// AuditTelegramLinkIssue — действие аудита выдачи кода.
	AuditTelegramLinkIssue = "telegram_link.issue"
	// AuditTelegramLinkUnlink — действие аудита отвязки Telegram.
	AuditTelegramLinkUnlink = "telegram_link.unlink"
	// telegramLinkCodeBytes задаёт 128 случайных бит кода привязки.
	telegramLinkCodeBytes = 16
	// telegramLinkIssueLimit ограничивает число выдач за скользящий час.
	telegramLinkIssueLimit = 5
)

var (
	// ErrTelegramAlreadyLinked требует явной отвязки перед новой привязкой.
	ErrTelegramAlreadyLinked = errors.New("telegram already linked")
	// ErrTelegramLinkRateLimited означает, что исчерпан часовой лимит выдачи кодов.
	ErrTelegramLinkRateLimited = errors.New(
		"telegram link code issue rate exceeded",
	)
	// ErrPasswordChangeRequired запрещает действие до обязательной смены пароля.
	ErrPasswordChangeRequired = errors.New("password change required")
	// ErrPermissionDenied означает потерю права на действие.
	ErrPermissionDenied = errors.New("permission denied")
)

// IssueTelegramLinkCode выдаёт код в одной транзакции с проверкой сессии, лимитом и аудитом.
// Актор аудита берётся из контекста. В БД сохраняется только хеш кода.
func (s *Sessions) IssueTelegramLinkCode(
	ctx context.Context,
	accountID, sessionID uuid.UUID,
) (string, time.Time, error) {
	var random [telegramLinkCodeBytes]byte

	if _, err := rand.Read(random[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("read random: %w", err)
	}

	code := base64.RawURLEncoding.EncodeToString(random[:])
	accID := pgtype.UUID{Bytes: accountID, Valid: true}

	var expires pgtype.Timestamptz

	err := store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		account, err := s.lockTelegramLinkSession(ctx, q, accID, sessionID)
		if err != nil {
			return err
		}

		if account.TelegramID != nil {
			return ErrTelegramAlreadyLinked
		}

		n, err := q.CountTelegramLinkIssues(ctx, accID)
		if err != nil {
			return fmt.Errorf("count telegram link issues: %w", err)
		}

		if n >= telegramLinkIssueLimit {
			return ErrTelegramLinkRateLimited
		}

		expires, err = q.UpsertTelegramLinkCode(
			ctx,
			sqlcgen.UpsertTelegramLinkCodeParams{
				AccountID: accID, CodeHash: HashToken(code),
			},
		)
		if err != nil {
			return fmt.Errorf("upsert telegram link code: %w", err)
		}

		if err := q.InsertTelegramLinkIssue(ctx, accID); err != nil {
			return fmt.Errorf("record telegram link issue: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action: AuditTelegramLinkIssue, ObjectType: objAccount,
			ObjectKey: accountID.String(), Result: audit.ResultSuccess,
		})
	})
	if errors.Is(err, ErrTelegramAlreadyLinked) {
		s.recordTelegramLinkRejection(
			ctx,
			AuditTelegramLinkIssue,
			audit.ResultConflict,
		)
	}

	if err != nil {
		return "", time.Time{}, err
	}

	return code, expires.Time, nil
}

// AuditTelegramLinkRejection записывает отказ после отката операции без ключа объекта и деталей.
func (s *Sessions) AuditTelegramLinkRejection(
	ctx context.Context,
	action string,
	result audit.Result,
) error {
	return audit.Write(ctx, sqlcgen.New(s.pool), audit.Event{
		Action: action, ObjectType: objAccount, Result: result,
	})
}

// recordTelegramLinkRejection сохраняет исходный отказ при сбое аудита.
func (s *Sessions) recordTelegramLinkRejection(
	ctx context.Context,
	action string,
	result audit.Result,
) {
	if err := s.AuditTelegramLinkRejection(ctx, action, result); err != nil {
		slog.ErrorContext(
			ctx,
			"write telegram link audit event",
			"action",
			action,
			"result",
			result,
			"error",
			err,
		)
	}
}

// lockTelegramLinkSession проверяет сессию под блокировкой учётки, которую берёт смена пароля.
func (s *Sessions) lockTelegramLinkSession(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
	sessionID uuid.UUID,
) (sqlcgen.LockAccountForTelegramLinkRow, error) {
	account, err := q.LockAccountForTelegramLink(ctx, accID)
	if errors.Is(err, pgx.ErrNoRows) {
		return account, ErrInvalidCredentials
	}

	if err != nil {
		return account, fmt.Errorf("lock account for telegram link: %w", err)
	}

	now := s.now()
	if statusErr := credentialAccountStatus(
		now,
		account.Source,
		account.Role,
		account.Disabled,
		account.AdDenied,
		account.AdCheckedAt,
	); statusErr != nil {
		return account, statusErr
	}

	_, err = q.LockActiveSession(ctx, sqlcgen.LockActiveSessionParams{
		ID:        pgtype.UUID{Bytes: sessionID, Valid: true},
		AccountID: accID,
		IdleBefore: pgtype.Timestamptz{
			Time:  now.Add(-IdleTimeout),
			Valid: true,
		},
		CreatedBefore: pgtype.Timestamptz{
			Time:  now.Add(-AbsoluteTimeout),
			Valid: true,
		},
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return account, ErrInvalidCredentials
	}

	if err != nil {
		return account, fmt.Errorf("lock active session: %w", err)
	}

	if account.MustChangePassword {
		return account, ErrPasswordChangeRequired
	}

	return account, nil
}
