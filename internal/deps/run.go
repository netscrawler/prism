package deps

import (
	"context"
	"fmt"

	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// RunsUsingDeliveryResource возвращает видимые незавершённые запуски и признак скрытых ссылок.
func RunsUsingDeliveryResource(
	ctx context.Context,
	q *sqlcgen.Queries,
	kind string,
	id int32,
) ([]uuid.UUID, bool, error) {
	rows, err := q.ListRunsUsingDeliveryResource(
		ctx,
		sqlcgen.ListRunsUsingDeliveryResourceParams{
			Actor: actor(ctx), Kind: kind, ResourceID: id,
		},
	)
	if err != nil {
		return nil, false, fmt.Errorf("find runs using %s: %w", kind, err)
	}

	var ids []uuid.UUID

	for _, row := range rows {
		if row.Visible {
			ids = append(ids, uuid.UUID(row.ID.Bytes))
		}
	}

	return ids, len(rows) > len(ids), nil
}

// RunsUsingSecrets группирует использующие секреты незавершённые запуски по имени секрета.
func RunsUsingSecrets(
	ctx context.Context,
	q *sqlcgen.Queries,
	names []string,
) (map[string][]uuid.UUID, bool, error) {
	rows, err := q.ListRunsUsingSecrets(
		ctx,
		sqlcgen.ListRunsUsingSecretsParams{
			SecretNames: names,
			Actor:       actor(ctx),
		},
	)
	if err != nil {
		return nil, false, fmt.Errorf("find runs using secrets: %w", err)
	}

	runs := make(map[string][]uuid.UUID)
	for _, row := range rows {
		if !row.Visible {
			continue
		}

		runs[row.Name] = append(runs[row.Name], uuid.UUID(row.ID.Bytes))
	}

	return runs, len(rows) > 0, nil
}

// RunsUsingScript проверяет все незавершённые запуски и возвращает ID видимых администратору.
func RunsUsingScript(
	ctx context.Context,
	q *sqlcgen.Queries,
	name string,
	accountID uuid.UUID,
) ([]uuid.UUID, bool, error) {
	rows, err := q.ListRunsUsingScript(ctx, sqlcgen.ListRunsUsingScriptParams{
		ScriptName: name,
		AccountID:  pgtype.UUID{Bytes: accountID, Valid: true},
	})
	if err != nil {
		return nil, false, fmt.Errorf("find runs using script: %w", err)
	}

	var visible []uuid.UUID

	for _, row := range rows {
		if row.Visible {
			visible = append(visible, uuid.UUID(row.ID.Bytes))
		}
	}

	return visible, len(rows) > 0, nil
}
