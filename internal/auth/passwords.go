package auth

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"prism/internal/audit"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Константы ниже задают смену и сброс локальных паролей.
const (
	// sourceLocal — источник учётки с локальным паролем.
	sourceLocal = "local"
	// objAccount — тип объекта аудита для событий паролей.
	objAccount = "account"
)

// ChangePassword меняет пароль учётки в одной транзакции под её блокировкой:
// завершает все её сессии, отзывает API-токены и коды привязки, пишет аудит
// и открывает новую сессию с новыми ID, токеном и CSRF. Неверный текущий
// пароль или не-local источник — ErrInvalidCredentials, пароль не меняется.
// Актор для аудита берётся из ctx. IP и UserAgent — для новой сессии.
func (s *Sessions) ChangePassword(
	ctx context.Context,
	accountID uuid.UUID,
	current, next string,
	ip netip.Addr,
	userAgent string,
) (Account, string, string, error) {
	if err := ValidatePassword(next); err != nil {
		return Account{}, "", "", err
	}

	token, err := newToken()
	if err != nil {
		return Account{}, "", "", err
	}

	csrf, err := newToken()
	if err != nil {
		return Account{}, "", "", err
	}

	// Обрезка по байтам может разорвать руну — битый хвост отбрасываем.
	if len(userAgent) > maxUserAgent {
		userAgent = strings.ToValidUTF8(userAgent[:maxUserAgent], "")
	}

	now := s.now()
	accID := pgtype.UUID{Bytes: accountID, Valid: true}
	ts := func(t time.Time) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: t, Valid: true}
	}

	var acc Account

	if err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, err := q.LockAccount(ctx, accID); err != nil {
			return fmt.Errorf("lock account: %w", err)
		}

		row, err := q.GetAccountByIDForUpdate(ctx, accID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidCredentials
		}

		if err != nil {
			return fmt.Errorf("get account: %w", err)
		}

		// Причины отказа наружу не различаются.
		if row.Source != sourceLocal || row.PasswordHash == nil {
			CheckDummy(current)

			return ErrInvalidCredentials
		}

		if !CheckPassword(*row.PasswordHash, current) {
			return ErrInvalidCredentials
		}

		newHash, err := HashPassword(next)
		if err != nil {
			return fmt.Errorf("hash password: %w", err)
		}

		if err = q.ChangeAccountPassword(
			ctx,
			sqlcgen.ChangeAccountPasswordParams{
				ID: accID, PasswordHash: &newHash,
			},
		); err != nil {
			return fmt.Errorf("change account password: %w", err)
		}

		sessions, tokens, codes, err := revokeAccountCredentials(
			ctx,
			q,
			accID,
			s.now,
		)
		if err != nil {
			return err
		}

		actx := audit.WithActor(ctx, audit.Actor{
			ID:     row.ID.Bytes,
			Login:  row.Login,
			IP:     ip,
			Method: audit.MethodSession,
		})

		if err := audit.Write(actx, q, audit.Event{
			Action:     "password.change",
			ObjectType: objAccount,
			ObjectKey:  row.Login,
			Result:     audit.ResultSuccess,
			Details: map[string]any{
				keySessions:  sessions,
				keyAPITokens: tokens,
				keyLinkCodes: codes,
			},
		}); err != nil {
			return err
		}

		p := sqlcgen.CreateSessionParams{
			ID: pgtype.UUID{Bytes: uuid.New(), Valid: true}, AccountID: accID,
			TokenHash: HashToken(token), CsrfToken: csrf,
			CreatedAt: ts(now), LastRequestAt: ts(now), UserAgent: userAgent,
		}
		if ip.IsValid() {
			p.Ip = &ip
		}

		if err := q.CreateSession(ctx, p); err != nil {
			return fmt.Errorf("create session: %w", err)
		}

		acc = Account{
			ID: row.ID.Bytes, Login: row.Login, DisplayName: row.DisplayName,
			Email: row.Email, Source: row.Source, Role: row.Role,
			Permissions: row.Permissions, TelegramLinked: row.TelegramLinked,
		}

		return nil
	}); err != nil {
		return Account{}, "", "", err
	}

	return acc, token, csrf, nil
}

// ResetPassword задаёт local-учётке новый пароль в одной транзакции под её
// блокировкой. Отзывает сессии, API-токены, коды привязки и публичные ссылки, снимает
// блокировку и ставит флаг обязательной смены пароля, пишет аудит от имени
// актора из ctx (админ). Учётка не найдена или её источник не local —
// models.ErrNotFound: локального пароля у неё нет.
func (s *Sessions) ResetPassword(
	ctx context.Context,
	accountID uuid.UUID,
	next string,
) error {
	if err := ValidatePassword(next); err != nil {
		return err
	}

	newHash, err := HashPassword(next)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	accID := pgtype.UUID{Bytes: accountID, Valid: true}

	if err := db.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, err := q.LockAccount(ctx, accID); err != nil {
			return fmt.Errorf("lock account: %w", err)
		}

		row, err := accountForUpdate(ctx, q, accID)
		if err != nil {
			return err
		}

		if row.Source != sourceLocal {
			return models.ErrNotFound
		}

		if err = q.ResetAccountPassword(
			ctx,
			sqlcgen.ResetAccountPasswordParams{
				ID: accID, PasswordHash: &newHash,
			},
		); err != nil {
			return fmt.Errorf("reset account password: %w", err)
		}

		sessions, tokens, codes, err := revokeAccountCredentials(
			ctx,
			q,
			accID,
			s.now,
		)
		if err != nil {
			return err
		}

		links, err := q.RevokeAccountPublicLinks(ctx, accID)
		if err != nil {
			return fmt.Errorf("revoke account public links: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action:     "password.reset",
			ObjectType: objAccount,
			ObjectKey:  row.Login,
			Result:     audit.ResultSuccess,
			Details: map[string]any{
				keySessions:    sessions,
				keyAPITokens:   tokens,
				keyLinkCodes:   codes,
				keyPublicLinks: links,
			},
		})
	}); err != nil {
		return err
	}

	return nil
}
