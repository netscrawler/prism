package auth

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgtype"
)

// Константы задают значения и ограничения для token cleanup.
const (
	// tokenRetention — срок хранения отозванных и просроченных токенов.
	tokenRetention = 24 * time.Hour
	// tokenCleanupInterval — период между очистками просроченных токенов.
	tokenCleanupInterval = 24 * time.Hour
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

// RunTokenCleanup чистит API-токены и историю выдачи кодов сразу, затем раз в сутки.
func (s *Sessions) RunTokenCleanup(ctx context.Context, log *slog.Logger) {
	t := time.NewTicker(tokenCleanupInterval)
	defer t.Stop()

	q := sqlcgen.New(s.pool)

	for {
		if n, err := s.PurgeTokens(ctx); err != nil {
			log.ErrorContext(ctx, "purge api tokens", "error", err)
		} else {
			log.InfoContext(ctx, "purge api tokens", slog.Int64("deleted", n))
		}

		if _, err := q.DeleteStaleTelegramLinkIssues(ctx); err != nil {
			log.ErrorContext(
				ctx,
				"purge stale telegram link issues",
				"error",
				err,
			)
		}

		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
