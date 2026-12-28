package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/dataset"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/pipeline"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/singleflight"
)

// DatasetQuery выбирает выход публикации и передаёт значения параметров.
type DatasetQuery struct {
	Table   string                     `json:"table"`
	Version *int                       `json:"version,omitempty"`
	Params  map[string]json.RawMessage `json:"params,omitempty"`
}

// DatasetResult содержит только выбранную таблицу.
type DatasetResult struct {
	Version int            `json:"version"`
	Table   string         `json:"table"`
	Columns []table.Column `json:"columns"`
	Rows    [][]any        `json:"rows"`
}

type datasetRun struct {
	root         *dataset.Plan
	publications map[sqlcgen.ResolveDatasetVersionParams][]dsl.Node
	graphs       map[*dataset.Plan]pipeline.Snapshot
	sources      *strings.Builder
	ready        <-chan singleflight.Result
}

// Query объединяет только вычисления. Каждый ожидающий заново подтверждает доступ.
func (m *DatasetManager) Query(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
) (DatasetResult, error) {
	run, err := m.beginDataset(ctx, id, query)
	if err != nil {
		return DatasetResult{}, err
	}

	return m.waitDataset(ctx, run)
}

// Все уровни проверяются в одном снимке БД, отдельно до исполнения и перед выдачей.
func (m *DatasetManager) datasetTx(
	ctx context.Context,
	fn func(*sqlcgen.Queries) error,
) error {
	err := pgx.BeginTxFunc(
		ctx,
		m.pool,
		pgx.TxOptions{IsoLevel: pgx.RepeatableRead},
		func(tx pgx.Tx) error {
			return fn(sqlcgen.New(tx))
		},
	)

	return queryError(err)
}

func (m *DatasetManager) beginDataset(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
) (datasetRun, error) {
	run, err := m.planDataset(ctx, id, query)
	if err != nil {
		return datasetRun{}, err
	}

	run.ready = m.startDataset(run)

	return run, nil
}

func (m *DatasetManager) planDataset(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
) (datasetRun, error) {
	run := datasetRun{
		publications: make(map[sqlcgen.ResolveDatasetVersionParams][]dsl.Node),
		graphs:       make(map[*dataset.Plan]pipeline.Snapshot),
		sources:      new(strings.Builder),
	}

	err := m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
		resolve := store.DatasetResolver(ctx, q)
		src := dataset.Source{
			ID:        id,
			Table:     query.Table,
			Version:   query.Version,
			Constants: query.Params,
		}

		root, err := dataset.Resolve(
			src,
			func(id uuid.UUID, version *int) (dataset.Publications, error) {
				if err := store.CheckDatasetUse(
					ctx,
					q,
					accessActor(ctx),
					id,
				); err != nil {
					return dataset.Publications{}, err
				}

				pub, err := resolve(id, version)
				if err != nil {
					return dataset.Publications{}, err
				}

				number := pub.Latest
				if version != nil {
					number = *version
				}

				key := sqlcgen.ResolveDatasetVersionParams{
					DatasetID: accessUUID(id),
					Version:   int64(number),
				}

				run.publications[key] = pub.Versions[number].Nodes

				return pub, nil
			},
		)
		if err != nil {
			return err
		}

		for key, nodes := range run.publications {
			if checkErr := store.CheckDatasetConnections(
				ctx,
				q,
				key.DatasetID.Bytes,
				nodes,
			); checkErr != nil {
				return checkErr
			}
		}

		run.root = root

		return run.prepare(ctx, q, m.snapshots, root)
	})

	return run, err
}

func queryError(err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, connection.ErrNotFound):
		return models.ErrNotFound
	case errors.Is(err, dataset.ErrInvalidQuery):
		return &auth.ValidationError{
			Field:   "table",
			Code:    "invalid_dataset_query",
			Message: "Проверьте таблицу, версию и параметры набора.",
		}

	default:
		return err
	}
}

func (r datasetRun) prepare(
	ctx context.Context,
	q *sqlcgen.Queries,
	s store.RunSnapshots,
	p *dataset.Plan,
) error {
	if _, ok := r.graphs[p]; ok {
		return nil
	}

	snap := pipeline.Snapshot{
		RunID: uuid.New(),
		DSL: dsl.Report{
			Nodes:      p.Definition.Nodes,
			Parameters: p.Definition.Parameters,
		},
		Params:   p.Params,
		Location: s.Location,
	}

	needed, err := s.LoadDataset(ctx, q, &snap, p.Selection.Output)
	if err != nil {
		return err
	}

	// Под тем же именем могло появиться другое подключение.
	for _, entry := range snap.Connections {
		fmt.Fprintf(
			r.sources,
			"/%s/%d",
			uuid.UUID(entry.ID.Bytes),
			entry.Revision,
		)
	}

	r.graphs[p] = snap
	for _, node := range needed {
		child := p.Inputs[node]
		if err := r.prepare(ctx, q, s, child); err != nil {
			return err
		}
	}

	return nil
}

func (r datasetRun) key() string {
	// Длина ключа индекса не зависит от числа подключений.
	return fmt.Sprintf(
		"%x",
		sha256.Sum256([]byte(r.root.Key+r.sources.String())),
	)
}

func (m *DatasetManager) startDataset(
	run datasetRun,
) <-chan singleflight.Result {
	return m.queries.DoChan(
		run.key(),
		func() (any, error) {
			ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
			defer cancel()

			return m.computeDataset(
				ctx,
				run,
				run.root,
				make(map[*dataset.Plan]*table.Table),
			)
		},
	)
}

func (m *DatasetManager) computeDataset(
	ctx context.Context,
	run datasetRun,
	p *dataset.Plan,
	done map[*dataset.Plan]*table.Table,
) (*table.Table, error) {
	inputs := make(map[string]*table.Table, len(p.Inputs))
	for id, child := range p.Inputs {
		if _, ok := run.graphs[child]; !ok {
			continue
		}

		if done[child] == nil {
			data, err := m.computeDataset(ctx, run, child, done)
			if err != nil {
				return nil, err
			}

			done[child] = data
		}

		inputs[id] = done[child]
	}

	return m.runner.RunDataset(ctx, run.graphs[p], p.Selection.Output, inputs)
}

func (m *DatasetManager) waitDataset(
	ctx context.Context,
	run datasetRun,
) (DatasetResult, error) {
	select {
	case <-ctx.Done():
		return DatasetResult{}, ctx.Err()
	case result := <-run.ready:
		if result.Err != nil {
			return DatasetResult{}, result.Err
		}

		err := m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
			return run.recheck(ctx, q)
		})
		if err != nil {
			return DatasetResult{}, err
		}

		data, ok := result.Val.(*table.Table)
		if !ok || data == nil {
			return DatasetResult{}, errors.New("missing dataset result")
		}

		return DatasetResult{
			Version: run.root.Selection.Version,
			Table:   run.root.Selection.Output.Table,
			Columns: data.Columns,
			Rows:    data.Rows,
		}, nil
	}
}

func (r datasetRun) recheck(ctx context.Context, q *sqlcgen.Queries) error {
	for key, nodes := range r.publications {
		if err := store.CheckDatasetUse(
			ctx,
			q,
			accessActor(ctx),
			key.DatasetID.Bytes,
		); err != nil {
			return err
		}

		if _, err := q.ResolveDatasetVersion(ctx, key); err != nil {
			return err
		}

		if err := store.CheckDatasetConnections(
			ctx,
			q,
			key.DatasetID.Bytes,
			nodes,
		); err != nil {
			return err
		}
	}

	for _, snap := range r.graphs {
		for _, entry := range snap.Connections {
			stamp, stampErr := q.GetConnectionStamp(
				ctx,
				sqlcgen.GetConnectionStampParams{
					Kind: string(entry.Kind),
					Name: entry.Name,
				},
			)
			if stampErr != nil {
				return stampErr
			}

			if stamp.ID != entry.ID || stamp.Revision != entry.Revision {
				return models.ErrNotFound
			}
		}
	}

	return nil
}

// ReadDataset читает источник отчёта с правами автора версии или черновика.
func (m *DatasetManager) ReadDataset(
	ctx context.Context,
	actor uuid.UUID,
	node dsl.Node,
	decls []params.Decl,
	values params.Values,
) (*table.Table, error) {
	if actor == uuid.Nil {
		return nil, models.ErrNotFound
	}

	var src dataset.Source

	if err := json.Unmarshal(node.Properties, &src); err != nil {
		return nil, err
	}

	raw, err := src.Bind(decls, values)
	if err != nil {
		return nil, err
	}

	ctx = auth.WithPrincipal(ctx, auth.Principal{AccountID: actor})

	result, err := m.Query(ctx, src.ID, DatasetQuery{
		Table:   src.Table,
		Version: src.Version,
		Params:  raw,
	})
	if err != nil {
		return nil, err
	}

	return &table.Table{Columns: result.Columns, Rows: result.Rows}, nil
}
