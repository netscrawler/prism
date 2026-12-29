package exploration

import (
	"context"
	"strings"
	"time"

	"prism/internal/export/table"
	"prism/internal/processor/duck"

	"github.com/google/uuid"
)

// Execute читает источник и сохраняет результат в личной DuckDB.
func (m *Sessions) Execute(
	ctx context.Context,
	owner, id uuid.UUID,
	read func(context.Context, int64) (*table.Table, error),
) (string, *table.Table, error) {
	limits, err := m.limits(ctx, owner)
	if err != nil {
		return "", nil, err
	}

	ctx, cancel := context.WithTimeout(
		ctx,
		time.Duration(limits.QuerySeconds)*time.Second,
	)
	defer cancel()

	var data *table.Table

	name := "result_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	err = m.use(
		ctx,
		owner,
		id,
		limits.ParallelQueries,
		func(db *duck.Session, _ string) error {
			result, readErr := read(ctx, limits.Rows)
			if readErr != nil {
				return readErr
			}

			if result != nil && int64(len(result.Rows)) > limits.Rows {
				return ErrLimit
			}

			data = result

			return db.Register(ctx, name, data)
		},
	)
	if err != nil {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}

		return "", nil, err
	}

	return name, data, nil
}
