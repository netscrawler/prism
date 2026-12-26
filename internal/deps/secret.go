package deps

import (
	"context"
	"encoding/json/v2"
	"fmt"

	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"

	"github.com/google/uuid"
)

// SecretUsage описывает узел src.http, включая узлы архивных отчётов.
type SecretUsage struct {
	Visible    bool
	ReportID   uuid.UUID
	ReportName string
	Archived   bool
	Node       dsl.Node
}

// SecretUsages группирует узлы по имени используемого секрета.
func SecretUsages(
	ctx context.Context,
	q *sqlcgen.Queries,
	names []string,
) (map[string][]SecretUsage, error) {
	rows, err := q.ListSecretUsage(
		ctx,
		sqlcgen.ListSecretUsageParams{SecretNames: names, Actor: actor(ctx)},
	)
	if err != nil {
		return nil, fmt.Errorf("list secret usages: %w", err)
	}

	usages := make(map[string][]SecretUsage)
	for _, row := range rows {
		usage := SecretUsage{
			Visible:    row.Visible,
			ReportID:   uuid.UUID(row.ID.Bytes),
			ReportName: row.Name,
			Archived:   row.Archived,
		}
		if err := json.Unmarshal(row.Node, &usage.Node); err != nil {
			return nil, fmt.Errorf(
				"decode HTTP node in report %s: %w",
				row.ID,
				err,
			)
		}

		usages[row.SecretName] = append(usages[row.SecretName], usage)
	}

	return usages, nil
}
