package service

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"time"

	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// DashboardVersion содержит метаданные публикации и документ при чтении по номеру.
type DashboardVersion struct {
	Version     int            `json:"version"`
	AuthorID    uuid.UUID      `json:"author_id"`
	PublishedAt time.Time      `json:"published_at"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Definition  jsontext.Value `json:"definition,omitempty"`
}

// Versions возвращает страницу истории от новых публикаций к старым.
func (m *DashboardManager) Versions(
	ctx context.Context,
	id uuid.UUID,
	limit, offset int,
) ([]DashboardVersion, int, error) {
	row, err := m.q.ListDashboardPublications(
		ctx,
		sqlcgen.ListDashboardPublicationsParams{
			DashboardID: accessUUID(id),
			Actor:       accessActor(ctx),
			PageSize:    int64(limit),
			PageOffset:  int64(offset),
		},
	)
	if err == nil && !canWriteDashboard(row.Level, dashboardDraftAction) {
		return nil, 0, auth.ErrPermissionDenied
	}

	return datasetPage[DashboardVersion](row.Level, row.Items, row.Total, err)
}

// Version читает неизменяемый документ по номеру публикации.
func (m *DashboardManager) Version(
	ctx context.Context,
	id uuid.UUID,
	version int,
) (DashboardVersion, error) {
	return dashboardPublication(ctx, m.q, id, version)
}

func dashboardPublication(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	version int,
) (DashboardVersion, error) {
	row, err := q.ReadDashboardPublication(
		ctx,
		sqlcgen.ReadDashboardPublicationParams{
			DashboardID: accessUUID(id),
			Actor:       accessActor(ctx),
			Version:     int64(version),
		},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DashboardVersion{}, models.ErrNotFound
	}

	if err != nil {
		return DashboardVersion{}, err
	}

	if !canWriteDashboard(row.Level, dashboardDraftAction) {
		return DashboardVersion{}, auth.ErrPermissionDenied
	}

	if row.Definition == nil {
		return DashboardVersion{}, models.ErrNotFound
	}

	return DashboardVersion{
		Version:     version,
		AuthorID:    row.AuthorID.Bytes,
		PublishedAt: row.PublishedAt.Time,
		Name:        *row.Name,
		Description: *row.Description,
		Definition:  row.Definition,
	}, nil
}

// DashboardComparison сопоставляет полные снимки двух публикаций.
type DashboardComparison struct {
	From DashboardVersion `json:"from"`
	To   DashboardVersion `json:"to"`
}

// Compare открывает обе публикации одного дашборда.
func (m *DashboardManager) Compare(
	ctx context.Context,
	id uuid.UUID,
	from, to int,
) (DashboardComparison, error) {
	first, err := m.Version(ctx, id, from)
	if err != nil {
		return DashboardComparison{}, err
	}

	second, err := m.Version(ctx, id, to)
	if err != nil {
		return DashboardComparison{}, err
	}

	return DashboardComparison{From: first, To: second}, nil
}

// Publish записывает проверенный черновик как следующую публикацию.
func (m *DashboardManager) Publish(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) error {
	return m.publish(ctx, id, revision, nil)
}

// Rollback восстанавливает черновик и публикует его под новым номером.
func (m *DashboardManager) Rollback(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	version int,
) error {
	return m.publish(ctx, id, revision, &version)
}

func (m *DashboardManager) publish(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	rollback *int,
) error {
	action := dashboardPublishAction
	if rollback != nil {
		action = dashboardRollbackAction
	}

	return m.write(ctx, id, action, func(q *sqlcgen.Queries) error {
		draft, err := lockDashboard(ctx, q, id, revision, action)
		if err != nil {
			return err
		}

		if rollback != nil {
			old, readErr := dashboardPublication(ctx, q, id, *rollback)
			if readErr != nil {
				return readErr
			}

			draft = DashboardDraft{
				Name:        old.Name,
				Description: old.Description,
				Definition:  old.Definition,
			}
		}

		if err := draft.save(ctx, q, id, draft.Definition, false); err != nil {
			return err
		}

		return q.PublishDashboard(ctx, sqlcgen.PublishDashboardParams{
			ID:       accessUUID(id),
			AuthorID: accessActor(ctx),
		})
	})
}

// Duplicate создаёт личный черновик без истории, назначений и согласий.
func (m *DashboardManager) Duplicate(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
) (uuid.UUID, error) {
	target := uuid.New()

	err := m.write(
		ctx,
		target,
		dashboardDuplicateAction,
		func(q *sqlcgen.Queries) error {
			draft, err := lockDashboard(
				ctx,
				q,
				id,
				revision,
				dashboardDuplicateAction,
			)
			if err != nil {
				return err
			}

			return draft.create(ctx, q, target, draft.Definition)
		},
	)
	if err != nil {
		return uuid.Nil, err
	}

	return target, nil
}
