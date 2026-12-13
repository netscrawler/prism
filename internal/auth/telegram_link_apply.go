package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/store"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	auditTelegramLinkApply = "telegram_link.apply"
)

// ErrInvalidTelegramLinkCode означает, что код привязки нельзя применить.
var ErrInvalidTelegramLinkCode = errors.New("invalid telegram link code")

// ApplyTelegramLinkCode потребляет код, привязывает Telegram ID отправителя и пишет аудит.
func (s *Sessions) ApplyTelegramLinkCode(
	ctx context.Context,
	code string,
	telegramID int64,
) error {
	if telegramID <= 0 ||
		len(code) != base64.RawURLEncoding.EncodedLen(telegramLinkCodeBytes) {
		return ErrInvalidTelegramLinkCode
	}

	var decoded [telegramLinkCodeBytes]byte

	n, err := base64.RawURLEncoding.Strict().Decode(decoded[:], []byte(code))
	if err != nil || n != len(decoded) {
		return ErrInvalidTelegramLinkCode
	}

	hash := HashToken(code)

	var actor audit.Actor

	applyErr := store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		account, err := q.LockAccountByTelegramLinkCode(ctx, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidTelegramLinkCode
		}

		if err != nil {
			return fmt.Errorf("lock account by telegram link code: %w", err)
		}

		_, err = q.ConsumeTelegramLinkCode(
			ctx, sqlcgen.ConsumeTelegramLinkCodeParams{
				AccountID: account.ID, CodeHash: hash,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidTelegramLinkCode
		}

		if err != nil {
			return fmt.Errorf("consume telegram link code: %w", err)
		}

		actor = audit.Actor{
			ID:     account.ID.Bytes,
			Login:  account.Login,
			Method: audit.MethodBot,
		}

		if account.MustChangePassword || credentialAccountStatus(
			s.now(), account.Source, account.Role,
			account.Disabled, account.AdDenied, account.AdCheckedAt,
		) != nil {
			return ErrInvalidTelegramLinkCode
		}

		if account.TelegramID != nil {
			return ErrTelegramAlreadyLinked
		}

		updated, err := q.SetAccountTelegramID(
			ctx,
			sqlcgen.SetAccountTelegramIDParams{
				ID: account.ID, TelegramID: &telegramID,
			},
		)
		if err != nil {
			var pgErr *pgconn.PgError

			if errors.As(err, &pgErr) && pgErr.Code == "23505" &&
				pgErr.ConstraintName == "accounts_telegram_id_key" {
				return ErrTelegramAlreadyLinked
			}

			return fmt.Errorf("set account telegram id: %w", err)
		}

		if updated == 0 {
			return ErrTelegramAlreadyLinked
		}

		return audit.Write(audit.WithActor(ctx, actor), q, audit.Event{
			Action: auditTelegramLinkApply, ObjectType: objAccount,
			ObjectKey: actor.ID.String(), Result: audit.ResultSuccess,
		})
	})

	if actor.Method == audit.MethodBot {
		actx := audit.WithActor(ctx, actor)

		switch {
		case errors.Is(applyErr, ErrTelegramAlreadyLinked):
			s.recordTelegramLinkRejection(
				actx,
				auditTelegramLinkApply,
				audit.ResultConflict,
			)

		case errors.Is(applyErr, ErrInvalidTelegramLinkCode):
			s.recordTelegramLinkRejection(
				actx,
				auditTelegramLinkApply,
				audit.ResultDenied,
			)
		}
	}

	return applyErr
}
