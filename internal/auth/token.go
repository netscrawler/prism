package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Константы ниже задают срок жизни и число API-токенов.
const (
	// tokenPrefix — префикс API-токена для его распознавания.
	tokenPrefix = "api_"
	// legacyTokenPrefix распознаёт токены, выпущенные до переименования API.
	legacyTokenPrefix = "lk_"
	// Префикс значения, который виден в списке: "api_" + 8 символов.
	tokenShownLen = len(tokenPrefix) + 8
	// maxAPITokens — максимальное число API-токенов учётной записи.
	maxAPITokens = 20
)

// ErrCredentialLimit — у учётки уже maxAPITokens действующих токенов.
var ErrCredentialLimit = errors.New("api token limit reached")

// CreatedToken — выпущенный токен; Token известен только в этом ответе.
type CreatedToken struct {
	// ID — уникальный идентификатор записи.
	ID uuid.UUID
	// Name — отображаемое имя.
	Name string
	// Prefix — открытая часть токена для отображения.
	Prefix string
	// Token — секретная часть токена, показываемая только при создании.
	Token string
	// CreatedAt — время создания записи.
	CreatedAt time.Time
	// ExpiresAt — время истечения срока действия.
	ExpiresAt time.Time
}

// CreateToken выпускает токен в одной транзакции под блокировкой учётки.
// name и ttlDays проверяет вызывающий. Актор для аудита берётся из ctx.
func (s *Sessions) CreateToken(
	ctx context.Context,
	accountID uuid.UUID,
	name string,
	ttlDays int,
) (CreatedToken, error) {
	raw, err := newToken()
	if err != nil {
		return CreatedToken{}, err
	}

	now := s.now()
	tok := tokenPrefix + raw
	t := CreatedToken{
		ID:        uuid.New(),
		Name:      name,
		Token:     tok,
		Prefix:    tok[:tokenShownLen],
		CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(ttlDays) * 24 * time.Hour),
	}

	accID := pgtype.UUID{Bytes: accountID, Valid: true}
	ts := func(v time.Time) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: v, Valid: true}
	}

	if err := store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		if err := s.lockCredentialAccount(ctx, q, accID); err != nil {
			return err
		}

		n, err := q.CountActiveAPITokens(
			ctx,
			sqlcgen.CountActiveAPITokensParams{
				AccountID: accID, Now: ts(now),
			},
		)
		if err != nil {
			return fmt.Errorf("count api tokens: %w", err)
		}

		if n >= maxAPITokens {
			return ErrCredentialLimit
		}

		if err := q.CreateAPIToken(ctx, sqlcgen.CreateAPITokenParams{
			ID:        pgtype.UUID{Bytes: t.ID, Valid: true},
			AccountID: accID, Name: name, TokenHash: HashToken(tok),
			Prefix: t.Prefix, CreatedAt: ts(now), ExpiresAt: ts(t.ExpiresAt),
		}); err != nil {
			return fmt.Errorf("create api token: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "token.create", ObjectType: "api_token",
			ObjectKey: t.ID.String(), Result: audit.ResultSuccess,
			Details: map[string]any{"name": name, "expires_at": t.ExpiresAt},
		})
	}); err != nil {
		return CreatedToken{}, err
	}

	return t, nil
}

// ListTokens — действующие (не отозванные) токены учётки, без значений.
func (s *Sessions) ListTokens(
	ctx context.Context,
	accountID uuid.UUID,
) ([]sqlcgen.ListAPITokensRow, error) {
	rows, err := sqlcgen.New(s.pool).ListAPITokens(
		ctx, pgtype.UUID{Bytes: accountID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}

	return rows, nil
}

// RevokeToken отзывает токен учётки. false — токена нет или он чужой;
// повторный отзыв — true без аудита.
func (s *Sessions) RevokeToken(
	ctx context.Context,
	accountID, tokenID uuid.UUID,
) (bool, error) {
	var found bool

	id := pgtype.UUID{Bytes: tokenID, Valid: true}
	accID := pgtype.UUID{Bytes: accountID, Valid: true}

	err := store.ExecTx(ctx, s.pool, func(q *sqlcgen.Queries) error {
		row, err := q.GetAPITokenForAccount(
			ctx,
			sqlcgen.GetAPITokenForAccountParams{
				ID: id, AccountID: accID,
			},
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}

		if err != nil {
			return fmt.Errorf("get api token: %w", err)
		}

		if found = true; row.RevokedAt.Valid {
			return nil
		}

		if _, err := q.RevokeAPIToken(ctx, sqlcgen.RevokeAPITokenParams{
			ID: id, AccountID: accID,
			RevokedAt: pgtype.Timestamptz{Time: s.now(), Valid: true},
		}); err != nil {
			return fmt.Errorf("revoke api token: %w", err)
		}

		return audit.Write(ctx, q, audit.Event{
			Action: "token.revoke", ObjectType: "api_token",
			ObjectKey: tokenID.String(), Result: audit.ResultSuccess,
		})
	})

	return found && err == nil, err
}

// LookupToken находит действующий API-токен и проверяет срок достоверности LDAP-прав.
func (s *Sessions) LookupToken(
	ctx context.Context,
	token string,
) (Principal, bool, error) {
	if !strings.HasPrefix(token, tokenPrefix) &&
		!strings.HasPrefix(token, legacyTokenPrefix) {
		return Principal{}, false, nil
	}

	q := sqlcgen.New(s.pool)

	row, err := q.GetAPITokenByHash(ctx, HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, false, nil
	}

	if err != nil {
		return Principal{}, false, fmt.Errorf("get api token: %w", err)
	}

	now := s.now()

	if row.RevokedAt.Valid || !now.Before(row.ExpiresAt.Time) {
		return Principal{}, false, nil
	}

	if err := credentialAccountStatus(
		now, row.Source, row.Role, row.Disabled, row.AdDenied, row.AdCheckedAt,
	); err != nil {
		if errors.Is(err, ErrInvalidCredentials) {
			return Principal{}, false, nil
		}

		return Principal{}, false, err
	}

	// Раз в минуту, чтобы не писать в БД на каждый запрос.
	if !row.LastUsedAt.Valid || now.Sub(row.LastUsedAt.Time) >= touchInterval {
		if err := q.TouchAPIToken(ctx, sqlcgen.TouchAPITokenParams{
			ID:         row.ID,
			LastUsedAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			slog.ErrorContext(ctx, "touch api token", slog.Any("error", err))
		}
	}

	return Principal{
		Method:             audit.MethodToken,
		TokenID:            row.ID.Bytes,
		AccountID:          row.AccountID.Bytes,
		Login:              row.Login,
		DisplayName:        row.DisplayName,
		Email:              row.Email,
		Source:             row.Source,
		Role:               row.Role,
		Permissions:        EffectivePermissions(row.Role, row.Permissions),
		MustChangePassword: row.MustChangePassword,
		TelegramLinked:     row.TelegramLinked,
	}, true, nil
}
