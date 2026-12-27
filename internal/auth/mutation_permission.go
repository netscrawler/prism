package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"prism/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CheckMutationPermission повторно проверяет полномочие под блокировкой учётки в транзакции записи.
func CheckMutationPermission(
	ctx context.Context,
	q *sqlcgen.Queries,
	perm Perm,
) error {
	principal, err := MutationPrincipal(ctx, q)
	if err != nil {
		return err
	}

	if !HasPerm(principal, perm) {
		return ErrPermissionDenied
	}

	return nil
}

// MutationPrincipal читает актуальные права и проверяет состояние под блокировкой учётки.
func MutationPrincipal(
	ctx context.Context,
	q *sqlcgen.Queries,
) (Principal, error) {
	principal, ok := PrincipalFrom(ctx)
	if !ok {
		return Principal{}, ErrInvalidCredentials
	}

	account, err := q.LockAccountForMutation(
		ctx,
		pgtype.UUID{Bytes: principal.AccountID, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, ErrInvalidCredentials
	}

	if err != nil {
		return Principal{}, fmt.Errorf("lock mutation account: %w", err)
	}

	if err := credentialAccountStatus(
		time.Now(),
		account.Source,
		account.Role,
		account.Disabled,
		account.AdDenied,
		account.AdCheckedAt,
	); err != nil {
		return Principal{}, err
	}

	if account.MustChangePassword {
		return Principal{}, ErrPasswordChangeRequired
	}

	principal.Role = account.Role
	principal.Permissions = EffectivePermissions(
		account.Role,
		account.Permissions,
	)

	return principal, nil
}

// LockPublicLinkAuthor проверяет актуальность полномочия публикации под блокировкой учётки.
func LockPublicLinkAuthor(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) error {
	if !id.Valid {
		return nil
	}

	account, err := q.LockAccountForMutation(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrPermissionDenied
	}

	if err != nil {
		return err
	}

	p := Principal{
		Role:        account.Role,
		Permissions: EffectivePermissions(account.Role, account.Permissions),
	}
	if account.Disabled || account.AdDenied || !HasPerm(p, PermPublishReports) {
		return ErrPermissionDenied
	}

	return credentialAccountStatus(
		time.Now(),
		account.Source,
		account.Role,
		account.Disabled,
		account.AdDenied,
		account.AdCheckedAt,
	)
}

// ReadRunAuthor проверяет актуальность учётки без блокировки и без привязки к сессии.
func ReadRunAuthor(
	ctx context.Context,
	q *sqlcgen.Queries,
	id pgtype.UUID,
) (Principal, *int64, error) {
	account, err := q.GetRunAuthor(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, nil, ErrInvalidCredentials
	}

	if err != nil {
		return Principal{}, nil, err
	}

	if err := credentialAccountStatus(
		time.Now(),
		account.Source,
		account.Role,
		account.Disabled,
		account.AdDenied,
		account.AdCheckedAt,
	); err != nil {
		return Principal{}, nil, err
	}

	if account.MustChangePassword {
		return Principal{}, nil, ErrPasswordChangeRequired
	}

	return Principal{
		AccountID:   id.Bytes,
		Email:       account.Email,
		Role:        account.Role,
		Permissions: EffectivePermissions(account.Role, account.Permissions),
	}, account.TelegramID, nil
}
