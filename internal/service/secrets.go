package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/keys"
	"prism/internal/models"
	"prism/internal/pkg/secret"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrSecretNameConflict    = errors.New("secret name is already in use")
	ErrSecretsKeyUnavailable = errors.New(
		"secrets encryption key is unavailable",
	)
)

type SecretValidationError struct {
	Field   string
	Message string
}

func (e *SecretValidationError) Error() string { return e.Message }

type SecretHostConflictError struct {
	Usage []deps.SecretUsage
}

func (e *SecretHostConflictError) Error() string {
	return "secret host is incompatible with HTTP nodes"
}

type SecretInUseError struct {
	Usage       []deps.SecretUsage
	RunIDs      []uuid.UUID
	Connections []uuid.UUID
}

func (e *SecretInUseError) Error() string { return "secret is in use" }

// SecretWriter меняет секреты ЛК с проверкой прав, ревизии и аудитом.
type SecretWriter struct {
	pool   *pgxpool.Pool
	cipher *secret.Cipher
}

func NewSecretWriter(
	pool *pgxpool.Pool,
	cipher *secret.Cipher,
) *SecretWriter {
	return &SecretWriter{pool: pool, cipher: cipher}
}

func (w *SecretWriter) Create(
	ctx context.Context,
	name, host, value string,
) (store.SecretDetails, error) {
	var created store.SecretMetadata

	err := db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermSecretsManage,
		); err != nil {
			return err
		}

		if err := validateSecretName(name); err != nil {
			return err
		}

		normalized, err := validateSecretInput(host, value)
		if err != nil {
			return err
		}

		created, err = w.insertSecret(ctx, q, name, normalized, value)

		return err
	})
	if err != nil {
		return store.SecretDetails{}, err
	}

	return store.SecretDetails{
		SecretMetadata: created,
		Actions:        auth.NewObjectActions(7, true),
	}, nil
}

func (w *SecretWriter) Update(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	host, value string,
) (store.SecretDetails, error) {
	var updated store.SecretDetails

	err := w.mutate(ctx, id, revision, false, func(
		q *sqlcgen.Queries, before store.SecretMetadata, usage []deps.SecretUsage, actions auth.ObjectActions,
	) error {
		normalized, err := validateSecretInput(host, value)
		if err != nil {
			return err
		}

		updated, err = w.replaceSecret(
			ctx,
			q,
			before,
			normalized,
			value,
			usage,
		)
		if err != nil {
			return err
		}

		runs, _, err := deps.RunsUsingSecrets(ctx, q, []string{before.Name})

		updated.Actions = actions
		updated.RunIDs = runs[before.Name]

		return err
	})
	if err != nil {
		return store.SecretDetails{}, err
	}

	return updated, nil
}

func (w *SecretWriter) Delete(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	return w.mutate(ctx, id, revision, true, func(
		q *sqlcgen.Queries, before store.SecretMetadata, usage []deps.SecretUsage, _ auth.ObjectActions,
	) error {
		return deleteSecret(ctx, q, before, usage)
	})
}

func (w *SecretWriter) insertSecret(
	ctx context.Context,
	q *sqlcgen.Queries,
	name, host, value string,
) (store.SecretMetadata, error) {
	ciphertext, err := w.encrypt(name, host, value)
	if err != nil {
		return store.SecretMetadata{}, err
	}

	actor, _ := audit.ActorFrom(ctx)
	row, err := q.InsertSecret(ctx, sqlcgen.InsertSecretParams{
		ID:    pgtype.UUID{Bytes: uuid.New(), Valid: true},
		Name:  name,
		Host:  host,
		Value: ciphertext,
		UpdatedByID: pgtype.UUID{
			Bytes: actor.ID,
			Valid: actor.ID != uuid.Nil,
		},
		UpdatedByLogin: actor.Login,
	})

	var conflict *pgconn.PgError

	if errors.Is(err, pgx.ErrNoRows) ||
		errors.As(err, &conflict) &&
			conflict.ConstraintName == "source_access_resource_name_key" {
		return store.SecretMetadata{}, ErrSecretNameConflict
	}

	if err != nil {
		return store.SecretMetadata{}, fmt.Errorf("insert secret: %w", err)
	}

	created := store.SecretMetadata(row)

	err = writeSecretAudit(ctx, q, "secret.create", created.ID, nil, &created)

	return created, err
}

func (w *SecretWriter) replaceSecret(
	ctx context.Context,
	q *sqlcgen.Queries,
	before store.SecretMetadata,
	normalized, value string,
	usage []deps.SecretUsage,
) (store.SecretDetails, error) {
	links, err := q.ListHTTPSecretConnections(
		ctx,
		sqlcgen.ListHTTPSecretConnectionsParams{
			Name:  before.Name,
			Actor: accessActor(ctx),
		},
	)
	if err != nil {
		return store.SecretDetails{}, err
	}

	if checkErr := validateHTTPConsumers(
		links,
		usage,
		normalized,
		value,
	); checkErr != nil {
		return store.SecretDetails{}, checkErr
	}

	provider := connection.NewStore(q, w.cipher)

	incompatible, err := store.CheckSecretHostChange(
		ctx, provider, before.Host, normalized, usage,
	)
	if err != nil {
		return store.SecretDetails{}, err
	}

	if len(incompatible) != 0 {
		return store.SecretDetails{}, &SecretHostConflictError{
			Usage: incompatible,
		}
	}

	ciphertext, err := w.encrypt(before.Name, normalized, value)
	if err != nil {
		return store.SecretDetails{}, err
	}

	actor, _ := audit.ActorFrom(ctx)

	row, err := q.ReplaceSecret(ctx, sqlcgen.ReplaceSecretParams{
		ID:    before.ID,
		Host:  normalized,
		Value: ciphertext,
		UpdatedByID: pgtype.UUID{
			Bytes: actor.ID,
			Valid: actor.ID != uuid.Nil,
		},
		UpdatedByLogin: actor.Login,
	})
	if err != nil {
		return store.SecretDetails{}, fmt.Errorf("replace secret: %w", err)
	}

	updated := store.SecretDetails{
		SecretMetadata: store.SecretMetadata(row),
		Usage:          usage,
	}

	err = writeSecretAudit(
		ctx,
		q,
		"secret.update",
		before.ID,
		&before,
		&updated.SecretMetadata,
	)

	return updated, err
}

func deleteSecret(
	ctx context.Context,
	q *sqlcgen.Queries,
	before store.SecretMetadata,
	usage []deps.SecretUsage,
) error {
	runs, inUse, err := deps.RunsUsingSecrets(ctx, q, []string{before.Name})
	if err != nil {
		return err
	}

	links, err := q.ListHTTPSecretConnections(
		ctx,
		sqlcgen.ListHTTPSecretConnectionsParams{
			Name: before.Name, Actor: accessActor(ctx),
		},
	)
	if err != nil {
		return err
	}

	if len(usage) != 0 || inUse || len(links) > 0 {
		used := &SecretInUseError{Usage: usage, RunIDs: runs[before.Name]}
		for _, link := range links {
			if link.Visible {
				used.Connections = append(
					used.Connections,
					uuid.UUID(link.ID.Bytes),
				)
			}
		}

		return used
	}

	if _, err := q.DeleteSecret(ctx, before.Name); err != nil {
		return fmt.Errorf("delete secret: %w", err)
	}

	return writeSecretAudit(
		ctx,
		q,
		"secret.delete",
		before.ID,
		&before,
		nil,
	)
}

func (w *SecretWriter) mutate(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	deleting bool,
	write func(*sqlcgen.Queries, store.SecretMetadata, []deps.SecretUsage, auth.ObjectActions) error,
) error {
	return db.ExecTx(ctx, w.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermSecretsManage,
		); err != nil {
			return err
		}

		row, actions, err := lockSecretEdit(ctx, q, id, deleting)
		if err != nil {
			return err
		}

		if row.Revision != revision {
			return &models.VersionConflictError{Current: row.Revision}
		}

		usages, err := deps.SecretUsages(ctx, q, []string{row.Name})
		if err != nil {
			return err
		}

		return write(q, row, usages[row.Name], actions)
	})
}

func validateSecretName(name string) error {
	if err := keys.Validate(name); err != nil {
		return &SecretValidationError{Field: "name", Message: err.Error()}
	}

	return nil
}

func validateSecretInput(host, value string) (string, error) {
	normalized, err := store.NormalizeSecretHost(host)
	if err != nil {
		return "", &SecretValidationError{
			Field:   "host",
			Message: "Expected a hostname or hostname:port",
		}
	}

	if len(value) < 1 || len(value) > 65536 {
		return "", &SecretValidationError{
			Field:   "value",
			Message: "Secret value must contain 1–65536 bytes",
		}
	}

	return normalized, nil
}

func (w *SecretWriter) encrypt(name, host, value string) (string, error) {
	if w.cipher == nil {
		return "", ErrSecretsKeyUnavailable
	}

	return w.cipher.Encrypt(name, host, value)
}

func secretAuditState(metadata *store.SecretMetadata) map[string]any {
	if metadata == nil {
		return nil
	}

	return map[string]any{
		"name":     metadata.Name,
		"host":     metadata.Host,
		"revision": metadata.Revision,
	}
}

func writeSecretAudit(
	ctx context.Context,
	q *sqlcgen.Queries,
	action string,
	id pgtype.UUID,
	before, after *store.SecretMetadata,
) error {
	return audit.Write(ctx, q, audit.Event{
		Action:     action,
		ObjectType: "secret",
		ObjectKey:  uuid.UUID(id.Bytes).String(),
		Result:     audit.ResultSuccess,
		Details: map[string]any{
			"before": secretAuditState(before),
			"after":  secretAuditState(after),
		},
	})
}

func lockSecretEdit(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	deleting bool,
) (store.SecretMetadata, auth.ObjectActions, error) {
	row, err := q.LockSecretMetadata(
		ctx,
		pgtype.UUID{Bytes: id, Valid: true},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, auth.ObjectActions{}, models.ErrNotFound
	}

	if err != nil {
		return row, auth.ObjectActions{}, fmt.Errorf("lock secret: %w", err)
	}

	policy, err := readSourceAccess(ctx, q, "secret", id)
	if err != nil {
		return row, auth.ObjectActions{}, err
	}

	actions := auth.NewObjectActions(policy.Mask, policy.CanManage)
	if !actions.Edit || deleting && !actions.Manage {
		return row, actions, auth.ErrPermissionDenied
	}

	return row, actions, nil
}

func validateHTTPConsumers(
	links []sqlcgen.ListHTTPSecretConnectionsRow,
	usage []deps.SecretUsage,
	host, value string,
) error {
	basic := false
	for _, link := range links {
		u, err := connection.ParseHTTPURL(link.BaseUrl)
		if err != nil || !secret.HostMatches(host, u) {
			return &SecretHostConflictError{}
		}

		basic = basic || link.Basic
	}

	if strings.Contains(value, ":") {
		return nil
	}

	for _, use := range usage {
		var props struct {
			Options struct {
				Auth string `json:"auth"`
			} `json:"options"`
		}

		if err := json.Unmarshal(use.Node.Properties, &props); err != nil {
			return err
		}

		basic = basic || props.Options.Auth == "basic"
	}

	if basic {
		return &SecretValidationError{
			Field:   "value",
			Message: "Значение несовместимо с используемой авторизацией.",
		}
	}

	return nil
}
