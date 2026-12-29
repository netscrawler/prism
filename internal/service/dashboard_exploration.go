package service

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DashboardPublication хранит фактические версии наборов, включая вложенные ссылки на latest.
type DashboardPublication struct {
	ID       uuid.UUID                             `json:"id"`
	Version  int64                                 `json:"version"`
	Datasets []sqlcgen.ResolveDatasetVersionParams `json:"datasets,omitempty"`
}

func (p *DashboardPublication) collectDatasets(graphs []dashboardGraph) {
	seen := make(map[sqlcgen.ResolveDatasetVersionParams]struct{})
	for _, g := range graphs {
		for _, run := range g.datasets {
			for key := range run.publications {
				seen[key] = struct{}{}
			}
		}
	}

	// Стабильный порядок позволяет объединять одинаковые зависимости в сессии.
	p.Datasets = slices.SortedFunc(
		maps.Keys(seen),
		func(a, b sqlcgen.ResolveDatasetVersionParams) int {
			return cmp.Or(
				bytes.Compare(a.DatasetID.Bytes[:], b.DatasetID.Bytes[:]),
				cmp.Compare(a.Version, b.Version),
			)
		},
	)
}

// ExplorePanel рассчитывает одну панель публикации с правами зрителя.
func (m *DashboardManager) ExplorePanel(
	ctx context.Context,
	id uuid.UUID,
	version int64,
	panel string,
	query DashboardQuery,
) (DashboardPanelResult, DashboardPublication, error) {
	p := DashboardPublication{ID: id, Version: version}

	result, err := m.ExecuteFiltered(ctx, id, DashboardQuery{
		explore: &p,
		Panels:  []string{panel},
		Values:  query.Values,
		Repeat:  query.Repeat,
	})
	if err != nil {
		return DashboardPanelResult{}, DashboardPublication{}, explorationDashboardError(
			err,
		)
	}

	selected := result.Panels[panel]
	if selected.Data == nil || selected.Error != "" {
		return DashboardPanelResult{}, DashboardPublication{}, models.ErrNotFound
	}

	return selected, p, nil
}

// CheckExplorationDashboard проверяет доступ к публикации и её источникам без расчёта.
func CheckExplorationDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	p DashboardPublication,
) error {
	if _, err := readDashboard(ctx, q, p.ID, false); err != nil {
		return err
	}

	doc, publication, err := publishedDashboard(ctx, q, p.ID)
	if err != nil {
		return err
	}

	if publication.Version != p.Version {
		return models.ErrNotFound
	}

	if err := checkDashboardSources(ctx, q, p.ID, doc); err != nil {
		return explorationDashboardError(err)
	}

	resolve := store.ApprovedDatasetResolver(ctx, q)
	for _, key := range p.Datasets {
		version := int(key.Version)
		if _, err := resolve(key.DatasetID.Bytes, &version); err != nil {
			return explorationDashboardError(err)
		}
	}

	return nil
}

func explorationDashboardError(err error) error {
	_, conflict := errors.AsType[*models.VersionConflictError](err)
	if conflict || errors.Is(err, auth.ErrPermissionDenied) ||
		errors.Is(err, connection.ErrNotFound) ||
		errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	return err
}
