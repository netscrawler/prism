package deps

import (
	"context"
	"fmt"

	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunsUsingDeliveryResource возвращает незавершённые запуски с получателем, чатом или кроном.
func RunsUsingDeliveryResource(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind string,
	id int32,
) ([]uuid.UUID, error) {
	rows, err := q.ListRunsUsingDeliveryResource(
		ctx,
		sqlcgen.ListRunsUsingDeliveryResourceParams{
			Kind: kind, ResourceID: id,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("find runs using %s: %w", kind, err)
	}

	return runIDs(rows), nil
}

// RunsUsingSecrets группирует использующие секреты незавершённые запуски по имени секрета.
func RunsUsingSecrets(
	ctx context.Context,
	q *sqlcgen.Queries,
	names []string,
) (map[string][]uuid.UUID, error) {
	rows, err := q.ListRunsUsingSecrets(ctx, names)
	if err != nil {
		return nil, fmt.Errorf("find runs using secrets: %w", err)
	}

	runs := make(map[string][]uuid.UUID)
	for _, row := range rows {
		runs[row.Name] = append(runs[row.Name], uuid.UUID(row.ID.Bytes))
	}

	return runs, nil
}

// RunsUsingScript возвращает незавершённые запуски со снимком библиотечного скрипта.
func RunsUsingScript(
	ctx context.Context,
	q *sqlcgen.Queries,
	name string,
) ([]uuid.UUID, error) {
	rows, err := q.ListRunsUsingScript(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("find runs using script: %w", err)
	}

	return runIDs(rows), nil
}

func runIDs(rows []pgtype.UUID) []uuid.UUID {
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = uuid.UUID(row.Bytes)
	}

	return ids
}
