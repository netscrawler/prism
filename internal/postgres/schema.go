package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// SchemaVersion читает версию схемы, если таблица содержит ровно одну строку.
func SchemaVersion(
	ctx context.Context,
	db interface {
		QueryRow(context.Context, string, ...any) pgx.Row
	},
) (int, error) {
	var version int

	if err := db.QueryRow(
		ctx,
		"select version from schema_info where (select count(*) from schema_info) = 1",
	).Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}

	return version, nil
}
