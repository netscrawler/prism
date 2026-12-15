package service

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/models"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func checkCtlActor(ctx context.Context) error {
	actor, ok := audit.ActorFrom(ctx)
	if !ok || actor.Method != audit.MethodCtl || actor.ID != uuid.Nil ||
		actor.Login == "" || actor.OpID == "" {
		return auth.ErrInvalidCredentials
	}

	return nil
}

// SetFromCtl создаёт секрет или заменяет его по имени от имени локальной команды ctl.
func (w *SecretWriter) SetFromCtl(
	ctx context.Context,
	name, host, value string,
) error {
	if err := checkCtlActor(ctx); err != nil {
		return err
	}

	normalized, err := validateSecretInput(host, value)
	if err != nil {
		return err
	}

	ciphertext, err := w.encrypt(name, normalized, value)
	if err != nil {
		return err
	}

	return db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		for {
			before, usages, readErr := secretForCtl(ctx, q, name)
			if readErr == nil {
				_, replaceErr := w.replaceSecret(
					ctx,
					q,
					before,
					normalized,
					ciphertext,
					usages,
				)

				return replaceErr
			}

			if !errors.Is(readErr, models.ErrNotFound) {
				return readErr
			}

			if keyErr := validateSecretName(name); keyErr != nil {
				return keyErr
			}

			_, insertErr := insertSecret(ctx, q, name, normalized, ciphertext)
			if !errors.Is(insertErr, ErrSecretNameConflict) {
				return insertErr
			}

			// Другой клиент вставил секрет после поиска. Перечитываем его под блокировкой.
		}
	})
}

// DeleteFromCtl удаляет свободный секрет по имени от имени локальной команды ctl.
func (w *SecretWriter) DeleteFromCtl(ctx context.Context, name string) error {
	if err := checkCtlActor(ctx); err != nil {
		return err
	}

	return db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		before, usages, err := secretForCtl(ctx, q, name)
		if err != nil {
			return err
		}

		return deleteSecret(ctx, q, before, usages)
	})
}

func secretForCtl(
	ctx context.Context,
	q *sqlcgen.Queries,
	name string,
) (store.SecretMetadata, []deps.SecretUsage, error) {
	row, err := q.LockSecretMetadataByName(ctx, name)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.SecretMetadata{}, nil, models.ErrNotFound
	}

	if err != nil {
		return store.SecretMetadata{}, nil, fmt.Errorf("lock secret: %w", err)
	}

	usages, err := deps.SecretUsages(ctx, q, []string{name})

	return store.SecretMetadata(row), usages[name], err
}
