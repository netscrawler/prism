package db

import (
	"context"
	"crypto/rand"
	"errors"

	"prism/internal/db/sqlcgen"

	"github.com/jackc/pgx/v5"
)

// DeliveryVersionKey возвращает единый ключ версий личных и общих назначений.
func DeliveryVersionKey(
	ctx context.Context,
	q *sqlcgen.Queries,
) ([]byte, error) {
	key, err := q.DeliveryVersionKey(ctx)
	if !errors.Is(err, pgx.ErrNoRows) {
		return key, err
	}

	key = make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		return nil, err
	}

	return q.InitDeliveryVersionKey(ctx, key)
}
