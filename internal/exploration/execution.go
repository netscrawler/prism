package exploration

import (
	"context"
	"slices"
	"strings"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type dependencies struct {
	connections, artifacts []pgtype.UUID
	datasets               []sqlcgen.ResolveDatasetVersionParams
}

func (d dependencies) publications() ([]pgtype.UUID, []int64) {
	ids := make([]pgtype.UUID, len(d.datasets))
	versions := make([]int64, len(d.datasets))

	for i, publication := range d.datasets {
		ids[i], versions[i] = publication.DatasetID, publication.Version
	}

	return ids, versions
}

func mergeIDs[T comparable](ids, extra []T) []T {
	for _, id := range extra {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}

	return ids
}

func (m *Sessions) execute(
	ctx context.Context,
	owner, id uuid.UUID,
	limits auth.EffectiveLimits,
	read func(context.Context, *session, int64) (*table.Table, dependencies, error),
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

			s.sources.connections = mergeIDs(
				s.sources.connections,
				source.connections,
			)
			s.sources.datasets = mergeIDs(s.sources.datasets, source.datasets)
			s.sources.artifacts = mergeIDs(
				s.sources.artifacts,
				source.artifacts,
			)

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
