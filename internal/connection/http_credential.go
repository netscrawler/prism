package connection

import (
	"context"
	"errors"
	"reflect"
	"strings"

	"prism/internal/db/sqlcgen"
	"prism/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	replaceCredential = "replace"
)

// HTTPCredential задаёт одну операцию над авторизацией HTTP.
type HTTPCredential struct {
	Action     string    `json:"action"`
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Host       string    `json:"host"`
	Value      string    `json:"value"`
	ETag       string    `json:"etag"`
	ConfirmAll bool      `json:"confirm_all"`
}

// CredentialLink содержит только доступные для показа данные ссылки.
type CredentialLink struct {
	Linked bool      `json:"linked"`
	ID     uuid.UUID `json:"id,omitzero"`
	Name   string    `json:"name,omitempty"`
}

// CredentialWriter проверяет или записывает секрет в транзакции подключения.
type CredentialWriter interface {
	WriteCredential(
		ctx context.Context,
		q *sqlcgen.Queries,
		cmd HTTPCredential,
		previous string,
		probe bool,
	) (id uuid.UUID, name, host string, err error)
}

func (link *CredentialLink) secretName() *string {
	if link == nil {
		return nil
	}

	return &link.Name
}

func (cmd HTTPCredential) valid() bool {
	switch cmd.Action {
	case "local":
		return cmd == (HTTPCredential{Action: cmd.Action})
	case "use":
		return cmd.ID != uuid.Nil &&
			cmd == (HTTPCredential{Action: cmd.Action, ID: cmd.ID})

	case "create":
		return cmd.ID == uuid.Nil && cmd.Name != "" && cmd.Host != "" &&
			cmd.Value != "" &&
			cmd.ETag == "" &&
			!cmd.ConfirmAll

	case replaceCredential:
		return cmd.ID != uuid.Nil && cmd.Name == "" && cmd.Host != "" &&
			cmd.Value != "" &&
			cmd.ETag != "" &&
			cmd.ConfirmAll

	default:
		return false
	}
}

func (input WriteInput) linked(previous string) bool {
	if input.HTTPCredential == nil {
		return previous != ""
	}

	return input.HTTPCredential.Action != "local"
}

func (s *Service) httpCredential(
	ctx context.Context,
	q *sqlcgen.Queries,
	config any,
	cmd *HTTPCredential,
	previous string,
	probe bool,
) (HTTPConfig, *CredentialLink, error) {
	cfg, ok := config.(HTTPConfig)
	if !ok {
		return cfg, nil, ErrInvalidMutation
	}

	var (
		id                uuid.UUID
		name, host, value string
		err               error
	)

	if cmd != nil && cmd.Action != "use" {
		if s.Credentials == nil {
			return cfg, nil, ErrMutationFailed
		}

		id, name, host, err = s.Credentials.WriteCredential(
			ctx,
			q,
			*cmd,
			previous,
			probe,
		)
		value = cmd.Value
	} else {
		row, lookupErr := lockCredential(ctx, q, cmd, previous)
		if lookupErr != nil {
			return cfg, nil, lookupErr
		}

		id, name, host = uuid.UUID(row.ID.Bytes), row.Name, row.Host

		if s.source.store.cipher == nil {
			return cfg, nil, ErrNoSecretsKey
		}

		value, err = s.source.store.cipher.Decrypt(name, host, row.Value)
	}

	if err != nil {
		return cfg, nil, err
	}

	target, err := ParseHTTPURL(cfg.BaseURL)
	if err != nil || target.User != nil || !secret.HostMatches(host, target) {
		return cfg, nil, invalidMutation("HTTP credential host mismatch")
	}

	if cfg.Auth == httpBasicAuth {
		user, password, ok := strings.Cut(value, ":")
		if !ok {
			return cfg, nil, invalidMutation("invalid basic credential")
		}

		if probe {
			cfg.User, cfg.Password = user, secret.String(password)
		}
	} else if probe {
		cfg.Token = secret.String(value)
	}

	return cfg, &CredentialLink{Linked: true, ID: id, Name: name}, nil
}

func lockCredential(
	ctx context.Context,
	q *sqlcgen.Queries,
	cmd *HTTPCredential,
	name string,
) (sqlcgen.LockHTTPCredentialRow, error) {
	var key pgtype.UUID

	if cmd != nil {
		key = pgtype.UUID{Bytes: cmd.ID, Valid: true}
	}

	row, err := q.LockHTTPCredential(
		ctx,
		sqlcgen.LockHTTPCredentialParams{ID: key, Name: name},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return row, ErrNotFound
	}

	if err != nil {
		return row, err
	}

	allowed, err := q.CanUseReportSource(
		ctx,
		sqlcgen.CanUseReportSourceParams{
			Actor: connectionActor(ctx),
			ID:    row.ID,
		},
	)
	if err != nil || allowed {
		return row, err
	}

	_, err = q.GetSecretMetadata(ctx, sqlcgen.GetSecretMetadataParams{
		Actor: connectionActor(ctx), ID: row.ID,
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return row, ErrNotFound
	case err != nil:
		return row, err
	default:
		return row, ErrForbidden
	}
}

func checkHTTPDestinations(
	ctx context.Context,
	q *sqlcgen.Queries,
	baseURL string,
	usage []Usage,
) error {
	target, err := ParseHTTPURL(baseURL)
	if err != nil {
		return ErrInvalidMutation
	}

	for _, u := range usage {
		for _, name := range u.HTTPSecrets {
			row, err := q.LockRunSecret(ctx, name)
			if err != nil {
				return err
			}

			if !secret.HostMatches(row.Host, target) {
				return invalidMutation("incompatible HTTP destination")
			}
		}
	}

	return nil
}

func sameHTTPConfig(before, after HTTPConfig) bool {
	if len(before.Headers) == 0 {
		before.Headers = nil
	}

	if len(after.Headers) == 0 {
		after.Headers = nil
	}

	return reflect.DeepEqual(before, after)
}
