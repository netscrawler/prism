package audit

import (
	"context"
	"log/slog"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// MinRetention задаёт минимальный и исходный срок хранения аудита.
	MinRetention = 365 * 24 * time.Hour
	// cleanupInterval задаёт период между очистками аудита.
	cleanupInterval = 24 * time.Hour
)

// RunRetention очищает просроченные события сразу и далее раз в сутки.
func RunRetention(
	ctx context.Context,
	q *sqlcgen.Queries,
	retention time.Duration,
	log *slog.Logger,
) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()

	for ctx.Err() == nil {
		deleted, err := purgeExpired(ctx, q, time.Now(), retention)
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			log.ErrorContext(ctx, "purge audit journal", slog.Any("error", err))
		} else {
			log.InfoContext(
				ctx,
				"purge audit journal",
				slog.Int64("deleted", deleted),
			)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func purgeExpired(
	ctx context.Context,
	q *sqlcgen.Queries,
	now time.Time,
	retention time.Duration,
) (int64, error) {
	return q.DeleteExpiredAuditEvents(ctx, pgtype.Timestamptz{
		Time:  now.Add(-max(retention, MinRetention)),
		Valid: true,
	})
}
