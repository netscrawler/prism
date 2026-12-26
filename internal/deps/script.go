package deps

import (
	"context"
	"fmt"

	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
)

// ScriptUsage описывает отчёт, текущий DSL которого использует Lua-скрипт.
type ScriptUsage struct {
	ReportID   uuid.UUID
	ReportName string
	Archived   bool
}

// ReportsUsingScript группирует отчёты, включая архивные, по точному имени скрипта.
func ReportsUsingScript(
	ctx context.Context,
	q *sqlcgen.Queries,
	names []string,
) (map[string][]ScriptUsage, bool, error) {
	rows, err := q.ListScriptUsage(
		ctx,
		sqlcgen.ListScriptUsageParams{Actor: actor(ctx), ScriptNames: names},
	)
	if err != nil {
		return nil, false, fmt.Errorf("list script usage: %w", err)
	}

	usages := make(map[string][]ScriptUsage)
	for _, row := range rows {
		if !row.Visible {
			continue
		}

		usages[row.ScriptName] = append(usages[row.ScriptName], ScriptUsage{
			ReportID:   uuid.UUID(row.ID.Bytes),
			ReportName: row.Name,
			Archived:   row.Archived,
		})
	}

	return usages, len(rows) > 0, nil
}
