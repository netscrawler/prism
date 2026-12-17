package auth

import (
	"context"
	"fmt"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// tokenRetention — срок хранения отозванных и просроченных токенов.
	tokenRetention = 24 * time.Hour
)

// PurgeTokens удаляет токены, истёкшие или отозванные больше суток назад.
func (s *Sessions) PurgeTokens(ctx context.Context) (int64, error) {
	before := pgtype.Timestamptz{
		Time:  s.now().Add(-tokenRetention),
		Valid: true,
	}

	n, err := sqlcgen.New(s.pool).DeleteStaleAPITokens(ctx, before)
	if err != nil {
		return 0, fmt.Errorf("delete stale api tokens: %w", err)
	}

	return n, nil
}

// PurgeSessions удаляет сессии по тем же срокам, что проверяются при входе.
func (s *Sessions) PurgeSessions(ctx context.Context) (int64, error) {
	now := s.now()

	n, err := sqlcgen.New(s.pool).DeleteStaleSessions(
		ctx,
		sqlcgen.DeleteStaleSessionsParams{
			IdleBefore: pgtype.Timestamptz{
				Time:  now.Add(-IdleTimeout),
				Valid: true,
			},
			CreatedBefore: pgtype.Timestamptz{
				Time:  now.Add(-AbsoluteTimeout),
				Valid: true,
			},
		},
	)
	if err != nil {
		return 0, fmt.Errorf("delete stale sessions: %w", err)
	}

	return n, nil
}
