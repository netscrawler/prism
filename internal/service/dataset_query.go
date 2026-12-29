package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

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
	Warning string         `json:"warning,omitempty"`
	Rows    [][]any        `json:"rows"`
}

type datasetConnection struct {
	connection.Entry

	destination string
}

type datasetRun struct {
	root         *dataset.Plan
	storage      map[*dataset.Plan]datasetConnection
	publications map[sqlcgen.ResolveDatasetVersionParams]dsl.Dataset
	graphs       map[*dataset.Plan]pipeline.Snapshot
	needed       map[*dataset.Plan][]string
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

// QueryForExploration возвращает выборку и все наборы для повторной проверки прав.
func (m *DatasetManager) QueryForExploration(
	ctx context.Context,
	id uuid.UUID,
	query DatasetQuery,
	rows int64,
) (DatasetResult, []sqlcgen.ResolveDatasetVersionParams, error) {
	run, err := m.beginDataset(ctx, id, query)
	if err != nil {
		return DatasetResult{}, nil, err
	}

	result, err := m.waitDataset(ctx, run)
	if err != nil {
		return DatasetResult{}, nil, err
	}

	if int64(len(result.Rows)) > rows {
		result.Rows = result.Rows[:rows]
	}

	return result, slices.Collect(maps.Keys(run.publications)), nil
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
	var run datasetRun

	err := m.datasetTx(ctx, func(q *sqlcgen.Queries) error {
		resolve := store.AuthorizedDatasetResolver(
			ctx,
			q,
			accessActor(ctx).Bytes,
		)
		src := dataset.Source{
			ID:        id,
			Table:     query.Table,
			Version:   query.Version,
			Constants: query.Params,
		}

		root, err := dataset.Resolve(src, resolve)
		if err != nil {
			return err
		}

		run = newDatasetRun(root)

		return run.prepare(ctx, q, m.snapshots, root)
	})

	return run, err
}

func newDatasetRun(root *dataset.Plan) datasetRun {
	return datasetRun{
		root:         root,
		publications: datasetPublications(root),
		graphs:       make(map[*dataset.Plan]pipeline.Snapshot),
		storage:      make(map[*dataset.Plan]datasetConnection),
		needed:       make(map[*dataset.Plan][]string),
	}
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

	decls, err := p.Definition.ExecutionParameters()
	if err != nil {
		return err
	}

	snap := pipeline.Snapshot{
		RunID: uuid.New(),
		DSL: dsl.Report{
			Nodes:      p.Definition.Nodes,
			Parameters: decls,
		},
		Params:   p.Params,
		Location: s.Location,
	}

	needed, err := s.LoadDataset(ctx, q, &snap, p.Selection.Output)
	if err != nil {
		return err
	}

	if name := p.Definition.StorageConnection; name != "" {
		entry, loadErr := s.Connections.ForRun(q).
			Get(ctx, connection.Postgres, name)
		if loadErr != nil {
			return loadErr
		}

		cfg, ok := entry.Config.(connection.PostgresConfig)
		if !ok {
			return connection.ErrNotFound
		}

		destination, destErr := cfg.DatasetDestination()
		if destErr != nil {
			return destErr
		}

		r.storage[p] = datasetConnection{Entry: entry, destination: destination}
	}

	r.needed[p] = needed
	r.graphs[p] = snap

	for _, node := range needed {
		child := p.Inputs[node]
		if err := r.prepare(ctx, q, s, child); err != nil {
			return err
		}
	}

	return nil
}

// Разрешения проверяются даже для веток, не участвующих в расчёте выхода.
func datasetPublications(
	root *dataset.Plan,
) map[sqlcgen.ResolveDatasetVersionParams]dsl.Dataset {
	pubs := make(map[sqlcgen.ResolveDatasetVersionParams]dsl.Dataset)

	var visit func(*dataset.Plan)

	visit = func(p *dataset.Plan) {
		key := sqlcgen.ResolveDatasetVersionParams{
			DatasetID: accessUUID(p.ID),
			Version:   int64(p.Selection.Version),
		}
		if _, ok := pubs[key]; ok {
			return
		}

		pubs[key] = p.Definition
		for _, child := range p.Inputs {
			visit(child)
		}
	}
	visit(root)

	return pubs
}

func (r datasetRun) connections() []datasetConnection {
	var entries []datasetConnection

	seen := make(map[*dataset.Plan]bool)

	var visit func(*dataset.Plan)

	visit = func(p *dataset.Plan) {
		if seen[p] {
			return
		}

		seen[p] = true
		for _, entry := range r.graphs[p].Connections {
			entries = append(entries, datasetConnection{Entry: entry})
		}

		if entry, ok := r.storage[p]; ok {
			entries = append(entries, entry)
		}

		for _, id := range r.needed[p] {
			visit(p.Inputs[id])
		}
	}
	visit(r.root)

	return entries
}

func (r datasetRun) key() string { return r.connectionKey(false) }

// Смена пароля разделяет выполняемые запросы, но не сбрасывает позицию в том же хранилище.
func (r datasetRun) connectionKey(inFlight bool) string {
	sources := sha256.New()
	fmt.Fprint(sources, r.root.Key)

	for _, entry := range r.connections() {
		if entry.destination != "" && !inFlight {
			fmt.Fprintf(
				sources,
				"/storage/%s/%q",
				uuid.UUID(entry.ID.Bytes),
				entry.destination,
			)

			continue
		}

		fmt.Fprintf(
			sources,
			"/%s/%d",
			uuid.UUID(entry.ID.Bytes),
			entry.Revision,
		)
	}

	return hex.EncodeToString(sources.Sum(nil))
}

type datasetValue struct {
	data       *table.Table
	staleUntil time.Time
}

func (m *DatasetManager) startDataset(
	run datasetRun,
) <-chan singleflight.Result {
	return m.queries.DoChan(run.connectionKey(true), func() (any, error) {
		ctx, cancel := context.WithTimeout(context.Background(), m.timeout)
		defer cancel()

		if run.root.Definition.Materialization != nil {
			return m.materialized(ctx, run)
		}

		if run.root.Definition.Cache != nil {
			return m.cachedDataset(ctx, run, run.key())
		}

		return m.computeDataset(ctx, run, make(map[*dataset.Plan]datasetValue))
	})
}

func (m *DatasetManager) computeDataset(
	ctx context.Context,
	run datasetRun,
	done map[*dataset.Plan]datasetValue,
) (result datasetValue, runErr error) {
	p := run.root
	if p.Definition.Cache == nil && p.Definition.Materialization == nil {
		start := time.Now()
		defer func() { m.recordDataset(ctx, p.ID, p.Selection.Version, run.key(), start, runErr) }()
	}

	inputs := make(map[string]*table.Table, len(run.needed[p]))

	var value datasetValue

	for _, id := range run.needed[p] {
		child := p.Inputs[id]
		input, ok := done[child]

		if !ok {
			nested := run

			nested.root = child

			var err error

			if child.Definition.Cache != nil ||
				child.Definition.Materialization != nil {
				nested.publications = datasetPublications(child)
				input, err = awaitDataset(ctx, m.startDataset(nested))
			} else {
				input, err = m.computeDataset(ctx, nested, done)
			}

			if err != nil {
				return datasetValue{}, err
			}

			done[child] = input
		}

		if !input.staleUntil.IsZero() &&
			(value.staleUntil.IsZero() || input.staleUntil.Before(value.staleUntil)) {
			value.staleUntil = input.staleUntil
		}

		inputs[id] = input.data
	}

	data, err := m.runner.RunDataset(
		ctx,
		run.graphs[p],
		p.Selection.Output,
		inputs,
	)

	value.data = data

	return value, err
}

func awaitDataset(
	ctx context.Context,
	ready <-chan singleflight.Result,
) (datasetValue, error) {
	select {
	case <-ctx.Done():
		return datasetValue{}, ctx.Err()
	case result := <-ready:
		if result.Err != nil {
			return datasetValue{}, result.Err
		}

		value, ok := result.Val.(datasetValue)
		if !ok || value.data == nil {
			return datasetValue{}, errors.New("missing dataset result")
		}

		return value, nil
	}
}

func (m *DatasetManager) waitDataset(
	ctx context.Context,
	run datasetRun,
) (DatasetResult, error) {
	value, err := awaitDataset(ctx, run.ready)
	if err != nil {
		return DatasetResult{}, err
	}

	return m.deliverDataset(ctx, run, value)
}

func (m *DatasetManager) deliverDataset(
	ctx context.Context,
	run datasetRun,
	value datasetValue,
) (DatasetResult, error) {
	err := m.datasetTx(
		ctx,
		func(q *sqlcgen.Queries) error { return run.recheck(ctx, q) },
	)
	if err != nil {
		return DatasetResult{}, err
	}

	var warning string

	if !value.staleUntil.IsZero() {
		if !time.Now().Before(value.staleUntil) {
			return DatasetResult{}, errors.New("dataset result expired")
		}

		warning = pipeline.DatasetStaleWarning
	}

	return DatasetResult{
		Version: run.root.Selection.Version,
		Table:   run.root.Selection.Output.Table,
		Columns: value.data.Columns,
		Rows:    value.data.Rows,
		Warning: warning,
	}, nil
}

func (r datasetRun) recheck(ctx context.Context, q *sqlcgen.Queries) error {
	for key := range r.publications {
		if err := store.CheckDatasetUse(
			ctx,
			q,
			accessActor(ctx),
			key.DatasetID.Bytes,
		); err != nil {
			return err
		}
	}

	return r.checkSources(ctx, q)
}

func (r datasetRun) checkSources(
	ctx context.Context,
	q *sqlcgen.Queries,
) error {
	for key, graph := range r.publications {
		if _, err := q.ResolveDatasetVersion(ctx, key); err != nil {
			return err
		}

		if err := store.CheckDatasetConnections(
			ctx,
			q,
			key.DatasetID.Bytes,
			graph,
		); err != nil {
			return err
		}
	}

	for _, entry := range r.connections() {
		if err := checkConnectionStamp(ctx, q, entry.Entry); err != nil {
			return err
		}
	}

	return nil
}

func checkConnectionStamp(
	ctx context.Context,
	q *sqlcgen.Queries,
	entry connection.Entry,
) error {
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

	return nil
}

// ReadDataset читает источник отчёта с правами автора версии или черновика.
func (m *DatasetManager) ReadDataset(
	ctx context.Context,
	actor uuid.UUID,
	node dsl.Node,
	decls []params.Decl,
	values params.Values,
) (*table.Table, string, error) {
	if actor == uuid.Nil {
		return nil, "", models.ErrNotFound
	}

	var src dataset.Source

	if err := json.Unmarshal(node.Properties, &src); err != nil {
		return nil, "", err
	}

	raw, err := src.Bind(decls, values)
	if err != nil {
		return nil, "", err
	}

	ctx = auth.WithPrincipal(ctx, auth.Principal{AccountID: actor})

	result, err := m.Query(ctx, src.ID, DatasetQuery{
		Table:   src.Table,
		Version: src.Version,
		Params:  raw,
	})
	if err != nil {
		return nil, "", err
	}

	return &table.Table{
		Columns: result.Columns,
		Rows:    result.Rows,
	}, result.Warning, nil
}
