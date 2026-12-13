package store

import (
	"context"
	"errors"
	"fmt"

	"support_bot/internal/models"

	"github.com/jackc/pgx/v5"
)

// VersionConflictError reports that the stored revision differs from the
// expected one; Current is the revision the caller should answer 409 with.
type VersionConflictError struct {
	// Current содержит актуальную версию записи при конфликте обновления.
	Current int64
}

// Error возвращает текст ошибки конфликта версий.
func (e *VersionConflictError) Error() string {
	return fmt.Sprintf("version conflict: current revision %d", e.Current)
}

// UpdateRevision runs a conditional update; both funcs must run in one
// transaction (q from ExecTx) — atomicity comes from `revision = $n` in the
// UPDATE, no explicit locks needed.
func UpdateRevision(
	ctx context.Context,
	update, current func(context.Context) (int64, error),
) (int64, error) {
	rev, err := update(ctx)
	if err == nil {
		return rev, nil
	}

	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("update revision: %w", err)
	}

	rev, err = current(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, models.ErrNotFound
	}

	if err != nil {
		return 0, fmt.Errorf("read current revision: %w", err)
	}

	return 0, &VersionConflictError{Current: rev}
}
