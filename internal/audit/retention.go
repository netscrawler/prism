package audit

import (
	"context"
	"fmt"
	"time"

	"support_bot/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// MinRetention задаёт минимальный и исходный срок хранения аудита.
	MinRetention = 365 * 24 * time.Hour
)

// RetentionCutoff возвращает срок, общий для чтения и очистки аудита.
func RetentionCutoff(now time.Time, retention time.Duration) time.Time {
	return now.Add(-max(retention, MinRetention))
}

// PurgeExpired удаляет события после минимального и настроенного сроков хранения.
func PurgeExpired(
	ctx context.Context,
	q *sqlcgen.Queries,
	retention time.Duration,
) (int64, error) {
	return purgeExpired(ctx, q, time.Now(), retention)
}

func purgeExpired(
	ctx context.Context,
	q *sqlcgen.Queries,
	now time.Time,
	retention time.Duration,
) (int64, error) {
	n, err := q.DeleteExpiredAuditEvents(ctx, pgtype.Timestamptz{
		Time:  RetentionCutoff(now, retention),
		Valid: true,
	})
	if err != nil {
		return 0, fmt.Errorf("delete expired audit events: %w", err)
	}

	return n, nil
}
