package exploration

import (
	"context"
	"slices"
	"strings"
	"time"

	"prism/internal/auth"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func (m *Sessions) execute(
	ctx context.Context,
	owner, id uuid.UUID,
	limits auth.EffectiveLimits,
	read func(context.Context, *session, int64) (*table.Table, pgtype.UUID, error),
) (string, *table.Table, error) {
	ctx, cancel := context.WithTimeout(
		ctx,
		time.Duration(limits.QuerySeconds)*time.Second,
	)
	defer cancel()

	var data *table.Table

	name := "result_" + strings.ReplaceAll(uuid.NewString(), "-", "")

	err := m.use(
		ctx,
		owner,
		id,
		limits.ParallelQueries,
		func(s *session) error {
			result, source, readErr := read(ctx, s, limits.Rows)
			if readErr != nil {
				return readErr
			}

			if result != nil && int64(len(result.Rows)) > limits.Rows {
				return ErrLimit
			}

			data = result

			if err := s.db.Register(ctx, name, data); err != nil {
				return err
			}

			if source.Valid && !slices.Contains(s.sources, source) {
				s.sources = append(s.sources, source)
			}

			return nil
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
