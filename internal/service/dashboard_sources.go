package service

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/dataset"
	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	dashboardSourceAction = "dashboard.source"
	connectionSource      = "connection"
)

func dashboardGraphs(doc dsl.Dashboard) [][]dsl.Node {
	graphs := [][]dsl.Node{doc.Nodes}
	for _, panel := range doc.Panels {
		if len(panel.Nodes) > 0 {
			graphs = append(graphs, panel.Nodes)
		}
	}

	return graphs
}

func replaceDashboardSources(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	doc dsl.Dashboard,
	keepPublished bool,
) error {
	ctx = connection.WithScope(ctx, connection.Scope{})

	keep := sqlcgen.PruneDashboardSourcesParams{
		DashboardID: accessUUID(id),
		Connections: []pgtype.UUID{},
		Datasets:    []pgtype.UUID{},
	}

	var sources []dataset.Source

	for _, nodes := range dashboardGraphs(doc) {
		refs, result, err := store.ValidateReportReferences(
			ctx,
			q,
			dsl.Report{Nodes: nodes},
			accessActor(ctx).Bytes,
		)
		if err != nil {
			return err
		}

		ids, err := store.DatasetConnectionIDs(ctx, q, nodes)
		if errors.Is(err, connection.ErrNotFound) || !result.Valid {
			return &auth.ValidationError{
				Field:   catalogDefinitionField,
				Code:    "invalid_source",
				Message: "Проверьте источники дашборда и разрешения на их использование.",
			}
		}

		if err != nil {
			return err
		}

		for _, source := range ids {
			keep.Connections = append(keep.Connections, accessUUID(source))
		}

		sources = append(sources, refs.Datasets...)
	}

	if keepPublished {
		published, err := publishedDashboardGraphs(ctx, q, id)
		if err != nil {
			return err
		}

		// Право автора на источники проверяем только для новой редакции.
		for _, nodes := range published {
			refs, err := dataset.Sources(dsl.Dataset{Nodes: nodes})
			if err != nil {
				return err
			}

			sources = append(sources, refs...)

			for i := range nodes {
				ids, err := store.DatasetConnectionIDs(ctx, q, nodes[i:i+1])
				if errors.Is(err, connection.ErrNotFound) {
					continue
				}

				if err != nil {
					return err
				}

				for _, source := range ids {
					keep.Connections = append(
						keep.Connections,
						accessUUID(source),
					)
				}
			}
		}
	}

	for _, source := range sources {
		keep.Datasets = append(keep.Datasets, accessUUID(source.ID))
	}

	if err := store.ReplaceDatasetSources(
		ctx,
		q,
		dashboardObject,
		id,
		sources,
	); err != nil {
		return err
	}

	return q.PruneDashboardSources(ctx, keep)
}

func publishedDashboardGraphs(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) ([][]dsl.Node, error) {
	doc, _, err := publishedDashboard(ctx, q, id)
	if errors.Is(err, models.ErrNotFound) {
		return nil, nil
	}

	return dashboardGraphs(doc), err
}

func publishedDashboard(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (dsl.Dashboard, int64, error) {
	var doc dsl.Dashboard

	row, err := q.CurrentDashboardGraph(ctx, accessUUID(id))

	if errors.Is(err, pgx.ErrNoRows) {
		return doc, 0, models.ErrNotFound
	}

	if err != nil {
		return doc, 0, err
	}

	err = json.Unmarshal(row.Definition, &doc)

	return doc, row.Version, err
}

// Для проверки источников редактор открывает черновик, зритель — публикацию.
func dashboardDocument(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (dsl.Dashboard, bool, error) {
	var doc dsl.Dashboard

	raw, err := q.DashboardSourceGraph(
		ctx,
		sqlcgen.DashboardSourceGraphParams{
			ID:    accessUUID(id),
			Actor: accessActor(ctx),
		},
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return doc, false, models.ErrNotFound
	}

	if err != nil {
		return doc, false, err
	}

	// После ожидания блокировки заново читаем назначения.
	row, err := readDashboard(ctx, q, id, false)
	if err != nil {
		return doc, false, err
	}

	if !canWriteDashboard(row.Level, dashboardDraftAction) {
		doc, _, err = publishedDashboard(ctx, q, id)

		return doc, false, err
	}

	err = json.Unmarshal(raw, &doc)

	return doc, true, err
}

func dashboardSourceRevision(
	ctx context.Context,
	q *sqlcgen.Queries,
	sourceID uuid.UUID,
	kind string,
) (int64, error) {
	switch kind {
	case connectionSource:
		return datasetConnectionRevision(ctx, q, sourceID)
	case datasetObject:
		return lifecycleRevision(ctx, q, sourceID, false)
	default:
		return 0, models.ErrNotFound
	}
}

// CheckSourceManager проверяет права до возврата ошибки If-Match.
func (m *DashboardManager) CheckSourceManager(
	ctx context.Context,
	id, sourceID uuid.UUID,
	kind string,
) error {
	if _, err := m.Get(ctx, id); err != nil {
		return err
	}

	_, err := dashboardSourceRevision(ctx, m.q, sourceID, kind)
	if errors.Is(err, auth.ErrPermissionDenied) {
		return m.AuditDenied(ctx, dashboardSourceAction)
	}

	return err
}

func dashboardPairs(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	nodes []dsl.Node,
) ([]sqlcgen.DashboardSourceApprovedParams, error) {
	ids, err := store.DatasetConnectionIDs(ctx, q, nodes)
	if err != nil {
		return nil, err
	}

	sources, err := dataset.Sources(dsl.Dataset{Nodes: nodes})
	if err != nil {
		return nil, err
	}

	pairs := make(
		[]sqlcgen.DashboardSourceApprovedParams,
		0,
		len(ids)+len(sources),
	)

	for _, source := range ids {
		pairs = append(pairs, sqlcgen.DashboardSourceApprovedParams{
			DashboardID:  accessUUID(id),
			ConnectionID: accessUUID(source),
		})
	}

	for _, source := range sources {
		pairs = append(pairs, sqlcgen.DashboardSourceApprovedParams{
			DashboardID: accessUUID(id),
			DatasetID:   accessUUID(source.ID),
		})
	}

	return pairs, nil
}

// SetSource подтверждает актуальную ревизию источника или отзывает согласие при нулевой ревизии.
func (m *DashboardManager) SetSource(
	ctx context.Context,
	id, sourceID uuid.UUID,
	kind string,
	revision int64,
) error {
	event := audit.Event{
		Action:     dashboardSourceAction,
		ObjectType: dashboardObject,
		ObjectKey:  id.String(),
		Details: map[string]any{
			"source_kind": kind,
			"source_id":   sourceID,
			"approved":    revision != 0,
		},
	}
	pair := sqlcgen.ApproveDashboardSourceParams{DashboardID: accessUUID(id)}
	perm := auth.PermReportsWrite

	switch kind {
	case connectionSource:
		perm = auth.PermConnectionsManage
		pair.ConnectionID = accessUUID(sourceID)

	case datasetObject:
		pair.DatasetID = accessUUID(sourceID)
	default:
		return models.ErrNotFound
	}

	err := writeCatalog(
		ctx,
		m.pool,
		m.log,
		perm,
		event,
		func(q *sqlcgen.Queries) error {
			var graphs [][]dsl.Node

			// Владелец источника может отозвать согласие даже у скрытого дашборда.
			if revision != 0 {
				doc, edit, err := dashboardDocument(ctx, q, id)
				if err != nil {
					return err
				}

				graphs = dashboardGraphs(doc)
				if edit {
					published, readErr := publishedDashboardGraphs(ctx, q, id)
					if readErr != nil {
						return readErr
					}

					graphs = append(graphs, published...)
				}
			}

			var err error

			if kind == connectionSource {
				_, err = q.LockDatasetConnection(ctx, pair.ConnectionID)
			} else {
				_, err = q.LockDataset(ctx, pair.DatasetID)
			}

			if err != nil {
				return err
			}

			current, err := dashboardSourceRevision(ctx, q, sourceID, kind)
			if err != nil {
				return err
			}

			if revision == 0 {
				return q.RevokeDashboardSource(
					ctx,
					sqlcgen.RevokeDashboardSourceParams(pair),
				)
			}

			if current != revision {
				return &models.VersionConflictError{Current: current}
			}

			return approveDashboardSource(ctx, q, graphs, pair)
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrNotFound
	}

	return err
}

func approveDashboardSource(
	ctx context.Context,
	q *sqlcgen.Queries,
	graphs [][]dsl.Node,
	pair sqlcgen.ApproveDashboardSourceParams,
) error {
	target := sqlcgen.DashboardSourceApprovedParams(pair)
	for _, nodes := range graphs {
		for i := range nodes {
			// Отсутствие другого подключения не мешает согласовать эту пару.
			pairs, err := dashboardPairs(
				ctx,
				q,
				pair.DashboardID.Bytes,
				nodes[i:i+1],
			)
			if errors.Is(err, connection.ErrNotFound) {
				continue
			}

			if err != nil {
				return err
			}

			if slices.Contains(pairs, target) {
				return q.ApproveDashboardSource(ctx, pair)
			}
		}
	}

	return models.ErrNotFound
}

func checkDashboardGraph(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	nodes []dsl.Node,
) error {
	pairs, err := dashboardPairs(ctx, q, id, nodes)
	if err != nil {
		return err
	}

	for _, pair := range pairs {
		approved, err := q.DashboardSourceApproved(ctx, pair)
		if err != nil {
			return err
		}

		if !approved {
			return auth.ErrPermissionDenied
		}
	}

	return dataset.ValidateSources(
		uuid.Nil,
		dsl.Dataset{Nodes: nodes},
		store.ApprovedDatasetResolver(ctx, q),
	)
}

// CheckSources проверяет доступ к данным, не открывая зрителю черновик.
func (m *DashboardManager) CheckSources(
	ctx context.Context,
	id uuid.UUID,
) error {
	return db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		doc, _, err := dashboardDocument(ctx, q, id)
		if err != nil {
			return err
		}

		return checkDashboardSources(ctx, q, id, doc)
	})
}

func checkDashboardSources(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	doc dsl.Dashboard,
) error {
	for _, nodes := range dashboardGraphs(doc) {
		err := checkDashboardGraph(ctx, q, id, nodes)
		if errors.Is(err, connection.ErrNotFound) ||
			errors.Is(err, dataset.ErrIncompatible) ||
			errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrPermissionDenied
		}

		if err != nil {
			return err
		}
	}

	return nil
}
