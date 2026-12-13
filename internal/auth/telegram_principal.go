package auth

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// TelegramPrincipalLookup загружает действующие права отправителя Telegram.
type TelegramPrincipalLookup func(context.Context, int64) (Principal, error)

// TelegramPrincipal загружает привязанную учётку и проверяет её состояние.
func (s *Sessions) TelegramPrincipal(
	ctx context.Context,
	telegramID int64,
) (Principal, error) {
	row, err := sqlcgen.New(s.pool).GetAccountByTelegramID(ctx, telegramID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrInvalidCredentials
	}

	if err != nil {
		return Principal{}, fmt.Errorf("get account by telegram id: %w", err)
	}

	if err := credentialAccountStatus(
		s.now(),
		row.Source,
		row.Role,
		row.Disabled,
		row.AdDenied,
		row.AdCheckedAt,
	); err != nil {
		return Principal{}, err
	}

	return Principal{
		AccountID:          row.ID.Bytes,
		Login:              row.Login,
		Source:             row.Source,
		Role:               row.Role,
		Permissions:        EffectivePermissions(row.Role, row.Permissions),
		MustChangePassword: row.MustChangePassword,
		TelegramLinked:     true,
		Method:             audit.MethodBot,
	}, nil
}

// AdminTelegramIDs возвращает привязки включённых администраторов с действующими правами.
func (s *Sessions) AdminTelegramIDs(ctx context.Context) ([]int64, error) {
	cutoff := pgtype.Timestamptz{Time: s.now().Add(-ldapMaxAge), Valid: true}

	ids, err := sqlcgen.New(s.pool).ListAdminTelegramIDs(ctx, cutoff)
	if err != nil {
		return nil, fmt.Errorf("list admin telegram ids: %w", err)
	}

	return ids, nil
}
