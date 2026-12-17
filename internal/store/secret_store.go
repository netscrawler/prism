package store

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SecretStore хранит зашифрованные секреты (таблица secrets).
// Без ключа доступны только метаданные.
type SecretStore struct {
	// q выполняет типизированные запросы к PostgreSQL.
	q *sqlcgen.Queries
	// cipher расшифровывает сохранённые секреты.
	cipher *secret.Cipher
}

// NewSecretStore создаёт хранилище зашифрованных секретов.
func NewSecretStore(pool *pgxpool.Pool, c *secret.Cipher) *SecretStore {
	return &SecretStore{q: sqlcgen.New(pool), cipher: c}
}

// errNoSecretsKey сообщает об отсутствии ключа шифрования секретов.
var errNoSecretsKey = errors.New("SECRETS_KEY is not set")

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
