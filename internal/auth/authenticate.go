package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// touchInterval — как часто обновляется last_request_at.
const (
	// touchInterval — минимальный интервал обновления времени последней активности.
	touchInterval = time.Minute
	// ldapMaxAge — максимальный срок достоверности прав AD.
	ldapMaxAge = 24 * time.Hour
)

// Principal — аутентифицированная учётка запроса.
type Principal struct {
	// SessionID — идентификатор серверной сессии.
	SessionID uuid.UUID
	// TokenID — идентификатор API-токена.
	TokenID uuid.UUID
	// AccountID — идентификатор учётной записи.
	AccountID uuid.UUID
	// Login — нормализованный логин учётной записи.
	Login string
	// DisplayName — отображаемое имя пользователя.
	DisplayName string
	// Email — адрес электронной почты.
	Email string
	// Source — источник учётной записи.
	Source string
	// Role — роль пользователя.
	Role string
	// Permissions — дополнительные полномочия учётной записи.
	Permissions []string
	// MustChangePassword — признак обязательной смены пароля.
	MustChangePassword bool
	// TelegramLinked — признак привязки Telegram к учётке.
	TelegramLinked bool
	// CSRFToken — токен защиты сессии от подделки запросов.
	CSRFToken string
	// Method — способ аутентификации.
	Method audit.Method // session | token
}

// principalKey изолирует сведения об аутентифицированном пользователе в контексте.
type principalKey struct{}

// WithPrincipal — сохраняет аутентифицированного пользователя в контексте.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom — извлекает аутентифицированного пользователя из контекста.
func PrincipalFrom(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)

	return p, ok
}

// EffectivePermissions — права роли: admin имеет оба полномочия,
// editor — выданные, остальные — никаких. Всегда не nil: в JSON получается [].
func EffectivePermissions(role string, stored []string) []string {
	switch role {
	case RoleAdmin:
		return []string{string(PermManageDelivery), string(PermPublishReports)}
	case RoleEditor:
		return append([]string{}, stored...)
	default:
		return []string{}
	}
}

// Lookup находит действующую сессию и проверяет срок достоверности LDAP-прав.
func (s *Sessions) Lookup(
	ctx context.Context,
	token string,
) (Principal, bool, error) {
	q := sqlcgen.New(s.pool)

	row, err := q.GetSessionByToken(ctx, HashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, false, nil
	}

	if err != nil {
		return Principal{}, false, fmt.Errorf("get session: %w", err)
	}

	now := s.now()
	idle := now.Sub(row.LastRequestAt.Time)

	if idle >= IdleTimeout ||
		now.Sub(row.CreatedAt.Time) >= AbsoluteTimeout {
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
	if idle >= touchInterval {
		if err := q.TouchSession(ctx, sqlcgen.TouchSessionParams{
			ID:            row.ID,
			LastRequestAt: pgtype.Timestamptz{Time: now, Valid: true},
		}); err != nil {
			slog.ErrorContext(ctx, "touch session", slog.Any("error", err))
		}
	}

	return Principal{
		Method:             audit.MethodSession,
		SessionID:          row.ID.Bytes,
		AccountID:          row.AccountID.Bytes,
		Login:              row.Login,
		DisplayName:        row.DisplayName,
		Email:              row.Email,
		Source:             row.Source,
		Role:               row.Role,
		Permissions:        EffectivePermissions(row.Role, row.Permissions),
		MustChangePassword: row.MustChangePassword,
		TelegramLinked:     row.TelegramLinked,
		CSRFToken:          row.CsrfToken,
	}, true, nil
}

// credentialAccountStatus проверяет запрет и срок достоверности перед использованием credentials.
func credentialAccountStatus(
	now time.Time,
	source, role string,
	disabled, adDenied bool,
	adCheckedAt pgtype.Timestamptz,
) error {
	if disabled || (source == sourceLDAP && (adDenied || role == roleNone)) {
		return ErrInvalidCredentials
	}

	if source == sourceLDAP &&
		(!adCheckedAt.Valid || now.Sub(adCheckedAt.Time) > ldapMaxAge) {
		return ErrLDAPUnavailable
	}

	return nil
}
