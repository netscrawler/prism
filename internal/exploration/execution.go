package exploration

import (
	"context"
	"slices"
	"strings"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/service"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type dependencies struct {
	incomplete             bool
	dashboards             []service.DashboardPublication
	connections, artifacts []pgtype.UUID
	datasets               []sqlcgen.ResolveDatasetVersionParams
}

func (req SQLRequest) dependencies(data TableData) (dependencies, error) {
	ids := dependencies{datasets: data.Datasets}
	if req.Kind == "dashboard" {
		p := data.Dashboard
		if p == nil || req.DashboardID == nil || p.ID != *req.DashboardID ||
			req.Version == nil || p.Version != int64(*req.Version) {
			return dependencies{}, models.ErrNotFound
		}

		ids.dashboards = []service.DashboardPublication{*p}
	}

	if req.ArtifactID != nil {
		ids.artifacts = []pgtype.UUID{pgID(*req.ArtifactID)}
	}

	return ids, nil
}

func (d *dependencies) publications() ([]pgtype.UUID, []int64) {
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

func (d *dependencies) addDashboard(p service.DashboardPublication) {
	for _, existing := range d.dashboards {
		if existing.ID == p.ID && existing.Version == p.Version &&
			slices.Equal(existing.Datasets, p.Datasets) {
			return
		}
	}

	d.dashboards = append(d.dashboards, p)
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

			// Как и права источников, учитываем все зарегистрированные входы сессии.
			s.sources.incomplete = s.sources.incomplete || source.incomplete
			s.sources.connections = mergeIDs(
				s.sources.connections,
				source.connections,
			)

			for _, p := range source.dashboards {
				s.sources.addDashboard(p)
			}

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
