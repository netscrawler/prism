package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SecretStore хранит зашифрованные секреты (таблица secrets).
// cipher может быть nil: тогда Set и Get возвращают ошибку.
type SecretStore struct {
	pool txBeginner

	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
	// cipher шифрует и расшифровывает сохранённые секреты.
	cipher *secret.Cipher
}

// NewSecretStore создаёт хранилище зашифрованных секретов.
func NewSecretStore(pool *pgxpool.Pool, c *secret.Cipher) *SecretStore {
	return &SecretStore{pool: pool, q: sqlcgen.New(pool), cipher: c}
}

// errNoSecretsKey сообщает об отсутствии ключа шифрования секретов.
var errNoSecretsKey = errors.New("SECRETS_KEY is not set")

// SecretInfo содержит имя секрета и хост, на который его разрешено отправлять.
type SecretInfo struct {
	// Name содержит имя секрета.
	Name string
	// Host содержит хост, с которым связан секрет.
	Host string
}

// Set сохраняет секрет, привязанный к хосту (host[:port], хранится в нижнем регистре).
func (s *SecretStore) Set(ctx context.Context, name, host, plain string) error {
	if s.cipher == nil {
		return errNoSecretsKey
	}

	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return errors.New("secret host is empty")
	}

	enc, err := s.cipher.Encrypt(name, host, plain)
	if err != nil {
		return err
	}

	if err := s.q.UpsertSecret(
		ctx,
		sqlcgen.UpsertSecretParams{
			Name: name, Value: enc, Host: host,
			ID: pgtype.UUID{Bytes: uuid.New(), Valid: true},
		},
	); err != nil {
		return fmt.Errorf("save secret %q: %w", name, err)
	}

	return nil
}

// Get расшифровывает секрет и регистрирует значение для маскирования в ошибках.
func (s *SecretStore) Get(
	ctx context.Context,
	name string,
) (value, host string, err error) {
	if s.cipher == nil {
		return "", "", errNoSecretsKey
	}

	row, err := s.q.GetSecret(ctx, name)
	if err != nil {
		if errors.Is(translateNoRows(err), models.ErrNotFound) {
			return "", "", fmt.Errorf("secret %q not found", name)
		}

		return "", "", fmt.Errorf("get secret %q: %w", name, err)
	}

	v, err := s.decrypt(name, row.Host, row.Value)
	if err != nil {
		return "", "", err
	}

	return v.Value(), row.Host, nil
}

func (s *SecretStore) decrypt(
	name, host, ciphertext string,
) (secret.String, error) {
	if s == nil || s.cipher == nil {
		return "", errNoSecretsKey
	}

	value, err := s.cipher.Decrypt(name, host, ciphertext)
	if err != nil {
		return "", err
	}

	v := secret.String(value)
	secret.Register(v)

	return v, nil
}

// List возвращает имена секретов и хосты, к которым они привязаны.
func (s *SecretStore) List(ctx context.Context) ([]SecretInfo, error) {
	rows, err := s.q.ListSecrets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}

	out := make([]SecretInfo, len(rows))
	for i, r := range rows {
		out[i] = SecretInfo{Name: r.Name, Host: r.Host}
	}

	return out, nil
}

// Delete удаляет секрет по имени.
func (s *SecretStore) Delete(ctx context.Context, name string) error {
	return ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if _, err := q.LockSecretForDelete(ctx, name); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("secret %q not found", name)
			}

			return fmt.Errorf("lock secret %q: %w", name, err)
		}

		used, err := q.ReportUsesSecret(ctx, name)
		if err != nil {
			return fmt.Errorf("find reports using secret %q: %w", name, err)
		}

		if used {
			return fmt.Errorf("secret %q is used by reports", name)
		}

		runs, err := deps.RunsUsingSecrets(ctx, q, []string{name})
		if err != nil {
			return err
		}

		if len(runs[name]) != 0 {
			return fmt.Errorf("secret %q is used by runs: %v", name, runs[name])
		}

		if _, err := q.DeleteSecret(ctx, name); err != nil {
			return fmt.Errorf("delete secret %q: %w", name, err)
		}

		return nil
	})
}
