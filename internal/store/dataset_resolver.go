package store

import (
	"context"
	"encoding/json/v2"
	"errors"

	"prism/internal/connection"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/params"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DatasetResolver читает каждую публикацию один раз в пределах проверки графа.
func DatasetResolver(
	ctx context.Context,
	q *sqlcgen.Queries,
) func(uuid.UUID, *int) (dataset.Publications, error) {
	cache := make(map[uuid.UUID]dataset.Publications)

	return func(id uuid.UUID, version *int) (dataset.Publications, error) {
		p := cache[id]
		requested := p.Latest

		if version != nil {
			requested = *version
		}

		if _, ok := p.Versions[requested]; ok {
			return p, nil
		}

		row, err := q.ResolveDatasetVersion(
			ctx,
			sqlcgen.ResolveDatasetVersionParams{
				DatasetID: pgtype.UUID{
					Bytes: id,
					Valid: true,
				},
				Version: int64(requested),
			},
		)
		if err != nil {
			return dataset.Publications{}, err
		}

		var definition dsl.Dataset

		if err := json.Unmarshal(row.Definition, &definition); err != nil {
			return dataset.Publications{}, err
		}

		if p.Versions == nil {
			p.Versions = make(map[int]dsl.Dataset)
		}

		if version == nil {
			p.Latest = int(row.Version)
		}

		p.Versions[int(row.Version)] = definition
		cache[id] = p

		return p, nil
	}
}

// CheckDatasetUse проверяет действующее право на чтение набора.
func CheckDatasetUse(
	ctx context.Context,
	q *sqlcgen.Queries,
	actor pgtype.UUID,
	id uuid.UUID,
) error {
	allowed, err := q.CanUseDatasets(
		ctx,
		sqlcgen.CanUseDatasetsParams{
			Ids:   []pgtype.UUID{{Bytes: id, Valid: true}},
			Actor: actor,
		},
	)
	if err != nil {
		return err
	}

	if !allowed {
		return models.ErrNotFound
	}

	return nil
}

// CheckReportDatasets проверяет привязки и доступ автора ко всей цепочке без выполнения.
func CheckReportDatasets(
	ctx context.Context,
	q *sqlcgen.Queries,
	actor uuid.UUID,
	nodes []dsl.Node,
	decls []params.Decl,
) error {
	if len(nodes) == 0 {
		return nil
	}

	if actor == uuid.Nil {
		return models.ErrNotFound
	}

	return CheckDatasetInputs(
		ctx,
		q,
		actor,
		dsl.Dataset{Nodes: nodes, Parameters: decls},
	)
}

// CheckDatasetInputs проверяет доступ ко всем источникам до получения комбинаций.
func CheckDatasetInputs(
	ctx context.Context,
	q *sqlcgen.Queries,
	actor uuid.UUID,
	d dsl.Dataset,
) error {
	err := dataset.ValidateSources(
		uuid.Nil,
		d,
		AuthorizedDatasetResolver(ctx, q, actor),
	)

	if errors.Is(err, pgx.ErrNoRows) ||
		errors.Is(err, dataset.ErrIncompatible) ||
		errors.Is(err, connection.ErrNotFound) {
		return models.ErrNotFound
	}

	return err
}

// AuthorizedDatasetResolver проверяет право использования и согласия каждой публикации.
func AuthorizedDatasetResolver(
	ctx context.Context,
	q *sqlcgen.Queries,
	actor uuid.UUID,
) func(uuid.UUID, *int) (dataset.Publications, error) {
	resolve := ApprovedDatasetResolver(ctx, q)

	return func(id uuid.UUID, version *int) (dataset.Publications, error) {
		if err := CheckDatasetUse(
			ctx,
			q,
			pgtype.UUID{Bytes: actor, Valid: true},
			id,
		); err != nil {
			return dataset.Publications{}, err
		}

		return resolve(id, version)
	}
}

// ApprovedDatasetResolver проверяет согласия подключений публикации.
// Вызывающий отдельно проверяет права потребителя на набор.
func ApprovedDatasetResolver(
	ctx context.Context,
	q *sqlcgen.Queries,
) func(uuid.UUID, *int) (dataset.Publications, error) {
	resolve := DatasetResolver(ctx, q)

	return func(id uuid.UUID, version *int) (dataset.Publications, error) {
		pub, err := resolve(id, version)
		if err != nil {
			return dataset.Publications{}, err
		}

		n := pub.Latest
		if version != nil {
			n = *version
		}

		return pub, CheckDatasetConnections(
			ctx,
			q,
			id,
			pub.Versions[n],
		)
	}
}
