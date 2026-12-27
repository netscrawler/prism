package service

import (
	"context"
	"errors"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/models"
	"prism/internal/pkg/httplib"
	"prism/internal/store"

	"github.com/google/uuid"
)

// WriteCredential использует транзакцию подключения для записи секрета и аудита.
func (w *SecretWriter) WriteCredential(
	ctx context.Context,
	q *sqlcgen.Queries,
	cmd connection.HTTPCredential,
	previous string,
	probe bool,
) (uuid.UUID, string, string, error) {
	if err := auth.CheckMutationPermission(
		ctx,
		q,
		auth.PermSecretsManage,
	); err != nil {
		return uuid.Nil, "", "", credentialError(err)
	}

	host, err := validateSecretInput(cmd.Host, cmd.Value)
	if err != nil {
		return uuid.Nil, "", "", connection.ErrInvalidMutation
	}

	if cmd.Action == "create" {
		if validateSecretName(cmd.Name) != nil {
			return uuid.Nil, "", "", connection.ErrInvalidMutation
		}

		if probe {
			return uuid.Nil, cmd.Name, host, nil
		}

		created, insertErr := w.insertSecret(ctx, q, cmd.Name, host, cmd.Value)

		return uuid.UUID(
				created.ID.Bytes,
			), cmd.Name, host, credentialError(
				insertErr,
			)
	}

	if cmd.Action != "replace" || !cmd.ConfirmAll {
		return uuid.Nil, "", "", connection.ErrInvalidMutation
	}

	before, actions, err := lockSecretEdit(ctx, q, cmd.ID, false)
	if err != nil {
		return uuid.Nil, "", "", credentialError(err)
	}

	if !actions.Use {
		return uuid.Nil, "", "", connection.ErrForbidden
	}

	if !probe && previous != before.Name {
		return uuid.Nil, "", "", connection.ErrInvalidMutation
	}

	if cmd.ETag != httplib.ETag("secret", cmd.ID.String(), before.Revision) {
		return uuid.Nil, "", "", &connection.RevisionConflictError{
			SecretID: cmd.ID,
			Current:  before.Revision,
		}
	}

	if !probe {
		err = w.replaceCredential(ctx, q, before, host, cmd.Value)
	}

	return cmd.ID, before.Name, host, err
}

func (w *SecretWriter) replaceCredential(
	ctx context.Context,
	q *sqlcgen.Queries,
	before store.SecretMetadata,
	host, value string,
) error {
	usages, err := deps.SecretUsages(ctx, q, []string{before.Name})
	if err != nil {
		return err
	}

	_, err = w.replaceSecret(
		ctx,
		q,
		before,
		host,
		value,
		usages[before.Name],
	)
	if _, ok := errors.AsType[*SecretHostConflictError](err); ok {
		return connection.ErrInvalidMutation
	}

	if _, ok := errors.AsType[*SecretValidationError](err); ok {
		return connection.ErrInvalidMutation
	}

	return credentialError(err)
}

func credentialError(err error) error {
	switch {
	case errors.Is(err, ErrSecretNameConflict):
		return connection.ErrSecretNameConflict
	case errors.Is(err, ErrSecretsKeyUnavailable):
		return connection.ErrNoSecretsKey
	case errors.Is(err, models.ErrNotFound):
		return connection.ErrNotFound
	case errors.Is(err, auth.ErrPermissionDenied),
		errors.Is(err, auth.ErrInvalidCredentials),
		errors.Is(err, auth.ErrPasswordChangeRequired):
		return connection.ErrForbidden
	default:
		return err
	}
}
