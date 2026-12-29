package service

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"strings"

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

// DatasetDraft содержит полное определение для редактирования.
type DatasetDraft struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Definition  jsontext.Value `json:"definition"`
}

func (d DatasetDraft) validate() (dsl.Dataset, error) {
	if strings.TrimSpace(d.Name) == "" || strings.ContainsRune(d.Name, 0) ||
		strings.ContainsRune(d.Description, 0) {
		return dsl.Dataset{}, &auth.ValidationError{
			Field:   datasetNameField,
			Code:    "invalid",
			Message: "Проверьте название и описание набора.",
		}
	}

	graph, result := dsl.ValidateDataset(d.Definition, dsl.ValidationContext{})
	if !result.Valid {
		issue := result.Fields[0]

		return dsl.Dataset{}, &auth.ValidationError{
			Field:   "definition" + issue.Path,
			Code:    issue.Code,
			Message: issue.Message,
		}
	}

	return graph, nil
}

func (d DatasetDraft) save(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	revision int64,
) error {
	_, err := q.UpdateDatasetDraft(ctx, sqlcgen.UpdateDatasetDraftParams{
		ID: accessUUID(id), Actor: accessActor(ctx), Revision: revision,
		Name: d.Name, Description: d.Description, Draft: d.Definition,
	})

	return err
}

// CreateDraft сохраняет личный набор только после проверки всех источников.
func (m *DatasetManager) CreateDraft(
	ctx context.Context,
	input DatasetDraft,
) (uuid.UUID, error) {
	id := uuid.New()

	err := m.writeDataset(
		ctx,
		id,
		"dataset.create",
		func(q *sqlcgen.Queries) error {
			return input.create(ctx, q, id)
		},
	)
	if err != nil {
		return uuid.Nil, err
	}

	return id, nil
}

func (d DatasetDraft) create(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) error {
	graph, err := d.validate()
	if err != nil {
		return err
	}

	_, err = q.CreateDatasetDraft(ctx, sqlcgen.CreateDatasetDraftParams{
		ID:          accessUUID(id),
		OwnerID:     accessActor(ctx),
		Name:        d.Name,
		Description: d.Description,
		Draft:       d.Definition,
	})
	if err != nil {
		return err
	}

	return checkDatasetSources(ctx, q, id, graph)
}

// Draft возвращает редактору исходный документ и ревизию для If-Match.
func (m *DatasetManager) Draft(
	ctx context.Context,
	id uuid.UUID,
) (DatasetDraft, int64, error) {
	var (
		draft    DatasetDraft
		revision int64
	)

	err := db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		var err error

		draft, revision, err = lockedDraft(ctx, q, id)
		if err != nil {
			return err
		}

		graph, err := draft.validate()
		if err != nil {
			return err
		}

		return checkDatasetSources(ctx, q, id, graph)
	})
	if err != nil {
		return DatasetDraft{}, 0, err
	}

	return draft, revision, nil
}

// SaveDraft заменяет определение без изменения опубликованных версий.
func (m *DatasetManager) SaveDraft(
	ctx context.Context,
	id uuid.UUID,
	revision int64,
	input DatasetDraft,
) error {
	return m.writeDataset(
		ctx,
		id,
		"dataset.draft",
		func(q *sqlcgen.Queries) error {
			_, current, err := lockedDraft(ctx, q, id)
			if err != nil {
				return err
			}

			if current != revision {
				return &models.VersionConflictError{Current: current}
			}

			graph, err := input.validate()
			if err != nil {
				return err
			}

			if err := checkDatasetSources(ctx, q, id, graph); err != nil {
				return err
			}

			return input.save(ctx, q, id, revision)
		},
	)
}

func (m *DatasetManager) writeDataset(
	ctx context.Context,
	id uuid.UUID,
	action string,
	write func(*sqlcgen.Queries) error,
) error {
	event := audit.Event{
		Action:     action,
		ObjectType: datasetObject,
		ObjectKey:  id.String(),
	}
	err := db.ExecTx(ctx, m.pool, func(q *sqlcgen.Queries) error {
		if err := auth.CheckMutationPermission(
			ctx,
			q,
			auth.PermReportsWrite,
		); err != nil {
			return err
		}

		if err := write(q); err != nil {
			return err
		}

		event.Result = audit.ResultSuccess

		return audit.Write(ctx, q, event)
	})

	if errors.Is(err, auth.ErrPermissionDenied) {
		return m.AuditDenied(ctx, action)
	}

	if _, ok := errors.AsType[*models.VersionConflictError](
		err,
	); ok ||
		errors.Is(err, ErrDatasetInUse) {
		event.Result = audit.ResultConflict

		return audit.WriteStandalone(ctx, m.pool, m.log, event, err)
	}

	return err
}

func lockedDraft(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
) (DatasetDraft, int64, error) {
	if _, err := q.LockDataset(ctx, accessUUID(id)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return DatasetDraft{}, 0, models.ErrNotFound
		}

		return DatasetDraft{}, 0, err
	}

	row, err := q.GetDataset(
		ctx,
		sqlcgen.GetDatasetParams{ID: accessUUID(id), Actor: accessActor(ctx)},
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DatasetDraft{}, 0, models.ErrNotFound
	}

	if err != nil {
		return DatasetDraft{}, 0, err
	}

	if row.Level != "edit" && row.Level != datasetManage {
		return DatasetDraft{}, 0, auth.ErrPermissionDenied
	}

	return DatasetDraft{
		Name:        row.Name,
		Description: row.Description,
		Definition:  row.Graph,
	}, row.Revision, nil
}

func invalidDatasetSource() error {
	return &auth.ValidationError{
		Field:   "definition",
		Code:    "invalid_source",
		Message: "Проверьте источники набора и разрешения на их использование.",
	}
}

func checkDatasetSources(
	ctx context.Context,
	q *sqlcgen.Queries,
	id uuid.UUID,
	graph dsl.Dataset,
) error {
	actor := accessActor(ctx)
	err := store.CheckDatasetEditor(ctx, q, id, actor.Bytes, graph)

	if errors.Is(err, connection.ErrNotFound) {
		return invalidDatasetSource()
	}

	if err != nil {
		return err
	}

	sources, err := dataset.Sources(graph)
	if err != nil {
		return invalidDatasetSource()
	}

	if len(sources) == 0 {
		return nil
	}

	ids := make([]pgtype.UUID, len(sources))
	for i, source := range sources {
		ids[i] = accessUUID(source.ID)
	}

	allowed, err := q.CanUseDatasets(
		ctx,
		sqlcgen.CanUseDatasetsParams{Ids: ids, Actor: actor},
	)
	if err != nil {
		return err
	}

	if !allowed {
		return invalidDatasetSource()
	}

	return nil
}
