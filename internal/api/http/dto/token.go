package dto

import (
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// CreateTokenRequest задаёт имя и срок действия нового API-токена.
type CreateTokenRequest struct {
	// Name имя ресурса.
	Name string `json:"name"`
	// TTLDays срок действия токена в днях, если задан.
	TTLDays *int `json:"ttl_days"`
}

// Token представляет API-токен без его секретного значения.
type Token struct {
	// ID идентификатор ресурса в строковом представлении.
	ID string `json:"id"`
	// Name имя ресурса.
	Name string `json:"name"`
	// Prefix открытый префикс токена для его распознавания.
	Prefix string `json:"prefix"`
	// CreatedAt время создания в формате ответа API.
	CreatedAt string `json:"created_at"`
	// ExpiresAt время окончания действия в формате ответа API.
	ExpiresAt string `json:"expires_at"`
	// LastUsedAt время последнего использования, если оно известно.
	LastUsedAt *string `json:"last_used_at"`
}

// TokenFrom преобразует строку базы данных в ответ об API-токене.
func TokenFrom(row sqlcgen.ListAPITokensRow) Token {
	out := Token{
		ID:        uuid.UUID(row.ID.Bytes).String(),
		Name:      row.Name,
		Prefix:    row.Prefix,
		CreatedAt: row.CreatedAt.Time.UTC().Format(TimeLayout),
		ExpiresAt: row.ExpiresAt.Time.UTC().Format(TimeLayout),
	}
	if row.LastUsedAt.Valid {
		used := row.LastUsedAt.Time.UTC().Format(TimeLayout)

		out.LastUsedAt = &used
	}

	return out
}

// CreatedToken представляет выданный API-токен с секретным значением.
type CreatedToken struct {
	// Token данные выданного API-токена.
	Token

	// Value открытое значение токена, выдаваемое при создании.
	Value string `json:"token"`
}

// NewCreatedToken создаёт ответ с открытым значением нового API-токена.
func NewCreatedToken(token auth.CreatedToken) CreatedToken {
	return CreatedToken{
		ID:        token.ID.String(),
		Name:      token.Name,
		Prefix:    token.Prefix,
		CreatedAt: token.CreatedAt.UTC().Format(TimeLayout),
		ExpiresAt: token.ExpiresAt.UTC().Format(TimeLayout),
		Value:     token.Token,
	}
}
