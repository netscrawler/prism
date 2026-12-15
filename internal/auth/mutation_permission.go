package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CheckMutationPermission повторно проверяет полномочие под блокировкой учётки в транзакции записи.
func CheckMutationPermission(
	ctx context.Context,
	q *sqlcgen.Queries,
	perm Perm,
) error {
	principal, ok := PrincipalFrom(ctx)
	if !ok {
		return ErrInvalidCredentials
	}

	account, err := q.LockAccountForMutation(
		ctx,
		pgtype.UUID{Bytes: principal.AccountID, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInvalidCredentials
	}

	if err != nil {
		return fmt.Errorf("lock mutation account: %w", err)
	}

	if err := credentialAccountStatus(
		time.Now(),
		account.Source,
		account.Role,
		account.Disabled,
		account.AdDenied,
		account.AdCheckedAt,
	); err != nil {
		return err
	}

	if account.MustChangePassword {
		return ErrPasswordChangeRequired
	}

	if !HasPerm(
		Principal{
			Role: account.Role,
			Permissions: EffectivePermissions(
				account.Role,
				account.Permissions,
			),
		},
		perm,
	) {
		return ErrPermissionDenied
	}

	return nil
}
