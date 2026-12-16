package auth

import (
	"context"
	"fmt"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Revoker отзывает выданные учётке доступы при отключении, удалении и потере
// эффективного полномочия публикации. Методы вызываются внутри транзакции
// изменения учётки — q это запросы той же транзакции; accountID — uuid.UUID
// учётки (реализации конвертируют его в pgtype.UUID для запросов sqlc).
// Количества отозванного идут в детали события аудита под ключами "sessions",
// "api_tokens", "link_codes" и "public_links" — как в password.change/reset.
type Revoker interface {
	// RevokeAccountCredentials отзывает сессии, API-токены и коды привязки, отменяет ожидающие запуски.
	RevokeAccountCredentials(
		ctx context.Context, q *sqlcgen.Queries, accountID uuid.UUID,
	) (sessions, tokens, codes int, err error)

	// RevokePublicLinks отзывает публичные ссылки учётки.
	RevokePublicLinks(
		ctx context.Context, q *sqlcgen.Queries, accountID uuid.UUID,
	) (int, error)
}

// PublicLinkRevoker отзывает публичные ссылки учётной записи в транзакции q.
type PublicLinkRevoker interface {
	// RevokeAccountLinks отзывает связанные с учётной записью ссылки.
	RevokeAccountLinks(
		ctx context.Context, q *sqlcgen.Queries, accountID uuid.UUID,
	) (int, error)
}

// CredentialRevoker отзывает сессии, API-токены и коды привязки в текущей транзакции.
type CredentialRevoker struct {
	// now — источник текущего времени.
	now func() time.Time
	// PublicLinks отзывает публичные ссылки учётки.
	PublicLinks PublicLinkRevoker
}

// NewCredentialRevoker создаёт Revoker по умолчанию; now — источник времени
// для метки отзыва API-токенов.
func NewCredentialRevoker(now func() time.Time) *CredentialRevoker {
	return &CredentialRevoker{now: now}
}

// RevokeAccountCredentials отзывает доступы и отменяет ожидающие запуски учётки.
func (r *CredentialRevoker) RevokeAccountCredentials(
	ctx context.Context,
	q *sqlcgen.Queries,
	accountID uuid.UUID,
) (sessions, tokens, codes int, err error) {
	id := pgtype.UUID{Bytes: accountID, Valid: true}
	if err := q.CancelQueuedAuthorRuns(ctx, id); err != nil {
		return 0, 0, 0, fmt.Errorf("cancel account runs: %w", err)
	}

	return revokeAccountCredentials(ctx, q, id, r.now)
}

// RevokePublicLinks отзывает публичные ссылки учётки.
func (r *CredentialRevoker) RevokePublicLinks(
	ctx context.Context,
	q *sqlcgen.Queries,
	accountID uuid.UUID,
) (int, error) {
	if r.PublicLinks != nil {
		return r.PublicLinks.RevokeAccountLinks(ctx, q, accountID)
	}

	n, err := q.RevokeAccountPublicLinks(
		ctx,
		pgtype.UUID{Bytes: accountID, Valid: true},
	)

	return int(n), err
}

// revokeAccountCredentials — общая логика отзыва сессий, API-токенов и кодов
// привязки учётки: [Sessions] использует её при смене или сбросе пароля,
// [CredentialRevoker] — при отключении учётки. Число отозванных данных возвращается для аудита.
func revokeAccountCredentials(
	ctx context.Context,
	q *sqlcgen.Queries,
	accID pgtype.UUID,
	now func() time.Time,
) (sessions, tokens, codes int, err error) {
	n, err := q.DeleteAccountSessions(ctx, accID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("delete account sessions: %w", err)
	}

	sessions = int(n)

	t, err := q.RevokeAllAPITokens(ctx, sqlcgen.RevokeAllAPITokensParams{
		AccountID: accID,
		RevokedAt: pgtype.Timestamptz{Time: now(), Valid: true},
	})
	if err != nil {
		return 0, 0, 0, fmt.Errorf("revoke api tokens: %w", err)
	}

	tokens = int(t)

	c, err := q.DeleteTelegramLinkCodes(ctx, accID)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("revoke link codes: %w", err)
	}

	return sessions, tokens, int(c), nil
}
