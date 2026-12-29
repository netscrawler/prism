package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/pipeline"
	"prism/internal/processor/duck"
	"prism/internal/store"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type datasetCollector struct {
	calls   atomic.Int32
	release chan error
}

func (f *datasetCollector) FetchSource(
	ctx context.Context,
	_ collector.SourceRequest,
) (*table.Table, error) {
	n := f.calls.Add(1)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case err := <-f.release:
		if err != nil {
			return nil, err
		}
	}

	return &table.Table{
		Columns: []table.Column{{Name: "id", Type: table.Integer}},
		Rows:    [][]any{{int64(n)}},
	}, nil
}

type datasetQueryFixture struct {
	manager       *DatasetManager
	collector     *datasetCollector
	owner, viewer context.Context
	root, child   uuid.UUID
	exec          func(string, ...any)
	publish       func(uuid.UUID, int, string)
}

const (
	ordersGraph = `{"schema_version":2,"nodes":[{"id":"orders","component":"src.postgres","connection":"pg","properties":{"query":"select 1"}}],"outputs":[{"node":"orders","table":"orders","columns":[{"name":"id","type":"integer"}]}]}`
)

func newDatasetQueryFixture(t *testing.T) datasetQueryFixture {
	t.Helper()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	owner := localAccountContext(t, pool, auth.RoleEditor)
	viewer := localAccountContext(t, pool, auth.RoleViewer)
	root, child := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()

		_, err := pool.Exec(t.Context(), sql, args...)
		require.NoError(t, err)
	}
	exec(
		`insert into connections(id,name,kind,properties,updated_by_id,updated_by_login,revision) values($1,'pg','postgres','{}',$2,'owner',1)`,
		uuid.New(),
		accessActor(owner),
	)
	exec(
		`insert into datasets(id,owner_id,name,description,draft) values($1,$3,'root','','{}'),($2,$3,'child','','{}')`,
		root,
		child,
		accessActor(owner),
	)
	exec(
		`insert into dataset_connections select $1,id,true from connections where name='pg'`,
		child,
	)
	exec(
		`insert into dataset_grants(dataset_id,account_id,level) values($1,$3,'use'),($2,$3,'use')`,
		root,
		child,
		accessActor(viewer),
	)

	publish := func(id uuid.UUID, version int, graph string) {
		exec(
			`insert into dataset_versions(dataset_id,version,name,description,definition) values($1,$2,'test','',$3)`,
			id,
			version,
			graph,
		)
	}

	publish(child, 1, ordersGraph)
	publish(
		root,
		1,
		fmt.Sprintf(
			`{"schema_version":2,"parameters":[{"name":"amount","type":"integer","default":1}],
 "nodes":[{"id":"nested","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}},
 {"id":"sales","component":"xf.sql","inputs":["nested"],"properties":{"sql":"select id + amount as total from nested, _params"}}],
 "outputs":[{"node":"sales","table":"sales","columns":[{"name":"total","type":"integer"}]}]}`,
			child,
		),
	)

	f := &datasetCollector{release: make(chan error, 4)}
	runner, err := pipeline.New(
		pipeline.Config{
			Workdir:           t.TempDir(),
			DuckDB:            duck.Config{Threads: 1},
			SourceParallelism: 1,
		},
		map[string]collector.SourceFetcher{"src.postgres": f},
	)
	require.NoError(t, err)

	provider, err := connection.NewProvider(t.Context(), sqlcgen.New(pool), nil)
	require.NoError(t, err)

	m := NewDatasetManager(
		pool,
		slog.Default(),
		runner,
		store.RunSnapshots{Connections: provider, Location: time.UTC},
		10*time.Second,
		t.TempDir(),
	)

	return datasetQueryFixture{
		manager: m, collector: f, owner: owner, viewer: viewer,
		root: root, child: child, exec: exec, publish: publish,
	}
}

func TestPostgresDatasetExploration(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	f.publishCached(f.child, lastSuccessCache)

	f.collector.release <- nil

	query := DatasetQuery{Table: "sales"}
	result, publications, err := f.manager.QueryForExploration(
		f.viewer, f.root, query, 1,
	)
	require.NoError(t, err)
	require.ElementsMatch(
		t,
		[]sqlcgen.ResolveDatasetVersionParams{
			{DatasetID: accessUUID(f.root), Version: 1},
			{DatasetID: accessUUID(f.child), Version: 2},
		},
		publications,
	)
	require.Equal(t, [][]any{{int64(2)}}, result.Rows)

	f.exec("update dataset_results set created_at=now()-interval '2 minutes'")

	f.collector.release <- errors.New("source failed")

	stale, _, err := f.manager.QueryForExploration(f.viewer, f.root, query, 1)
	require.NoError(t, err)
	require.Equal(t, result.Rows, stale.Rows)
	require.Equal(t, pipeline.DatasetStaleWarning, stale.Warning)
}

func TestPostgresDatasetQuery(t *testing.T) {
	t.Parallel()

	fixture := newDatasetQueryFixture(t)
	m, f := fixture.manager, fixture.collector
	owner, viewer := fixture.owner, fixture.viewer
	root, child := fixture.root, fixture.child
	exec, publish := fixture.exec, fixture.publish
	query := DatasetQuery{Table: "sales"}
	start := func(ctx context.Context, query DatasetQuery) datasetRun {
		t.Helper()

		run, startErr := m.beginDataset(ctx, root, query)
		require.NoError(t, startErr)

		return run
	}
	first := start(viewer, query)
	second := start(owner, query)
	cancelled, cancel := context.WithCancel(owner)
	third := start(cancelled, query)

	cancel()

	_, err := m.waitDataset(cancelled, third)
	require.ErrorIs(t, err, context.Canceled)

	f.release <- nil

	for _, req := range []struct {
		ctx context.Context
		run datasetRun
	}{{viewer, first}, {owner, second}} {
		result, waitErr := m.waitDataset(req.ctx, req.run)
		require.NoError(t, waitErr)
		require.Equal(t, [][]any{{int64(2)}}, result.Rows)
	}

	require.EqualValues(t, 1, f.calls.Load())

	first = start(viewer, query)
	second = start(owner, query)

	exec("delete from dataset_grants where dataset_id=$1", child)

	_, err = m.Query(viewer, root, query)
	require.ErrorIs(t, err, models.ErrNotFound)

	f.release <- nil

	_, err = m.waitDataset(viewer, first)
	require.ErrorIs(t, err, models.ErrNotFound)

	result, err := m.waitDataset(owner, second)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(3)}}, result.Rows)

	first = start(owner, query)
	second = start(
		owner,
		DatasetQuery{
			Table:  "sales",
			Params: map[string]json.RawMessage{"amount": json.RawMessage("2")},
		},
	)

	publish(child, 2, ordersGraph)

	third = start(owner, query)

	for range 3 {
		f.release <- nil
	}

	for _, run := range []datasetRun{first, second, third} {
		_, err = m.waitDataset(owner, run)
		require.NoError(t, err)
	}

	require.EqualValues(t, 5, f.calls.Load())

	f.release <- errors.New("source failed")

	_, err = m.Query(owner, root, query)
	require.Error(t, err)

	f.release <- nil

	_, err = m.Query(owner, root, query)
	require.NoError(t, err)
	require.EqualValues(t, 7, f.calls.Load())

	first = start(owner, query)

	exec("update connections set revision=revision+1 where name='pg'")

	second = start(owner, query)

	f.release <- nil

	f.release <- nil

	_, err = m.waitDataset(owner, first)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = m.waitDataset(owner, second)
	require.NoError(t, err)
	require.EqualValues(t, 9, f.calls.Load())

	first = start(owner, query)

	exec("update dataset_connections set approved=false")

	f.release <- nil

	_, err = m.waitDataset(owner, first)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = m.Query(owner, root, query)
	require.ErrorIs(t, err, models.ErrNotFound)
	require.EqualValues(t, 10, f.calls.Load())

	// Другой выход не вычисляем, но его разрешения относятся ко всей публикации.
	publish(root, 2, fmt.Sprintf(`{"schema_version":2,"nodes":[
 {"id":"nested","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}},
 {"id":"sales","component":"xf.sql","properties":{"sql":"select 1 as total"}}],
 "outputs":[{"node":"sales","table":"sales","columns":[{"name":"total","type":"integer"}]},
 {"node":"nested","table":"nested","columns":[{"name":"id","type":"integer"}]}]}`, child))

	_, err = m.Query(owner, root, query)
	require.ErrorIs(t, err, models.ErrNotFound)
	exec("update dataset_connections set approved=true")

	first = start(owner, query)

	exec("update dataset_connections set approved=false")

	_, err = m.waitDataset(owner, first)
	require.ErrorIs(t, err, models.ErrNotFound)
	require.EqualValues(t, 10, f.calls.Load())
}

func TestPostgresDatasetResults(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	dir := t.TempDir()
	sales := DatasetQuery{Table: "sales"}
	orders := DatasetQuery{Table: "orders"}
	amount := func(value string) DatasetQuery {
		return DatasetQuery{
			Table: "sales",
			Params: map[string]json.RawMessage{
				"amount": json.RawMessage(value),
			},
		}
	}
	refresh := func(id uuid.UUID, query DatasetQuery) error {
		f.collector.release <- nil

		return f.manager.RefreshResult(f.owner, dir, id, query)
	}
	check := func(query DatasetQuery, total int64) {
		t.Helper()

		got, err := f.manager.StoredResult(f.viewer, dir, f.root, query)
		require.NoError(t, err)
		require.Equal(t, DatasetResult{
			Version: 1, Table: "sales",
			Columns: []table.Column{{Name: "total", Type: table.Integer}},
			Rows:    [][]any{{total}},
		}, got)
	}
	missing := func(id uuid.UUID, query DatasetQuery) {
		t.Helper()

		got, err := f.manager.StoredResult(f.viewer, dir, id, query)
		require.ErrorIs(t, err, models.ErrNotFound)
		require.Empty(t, got)
	}

	require.NoError(t, refresh(f.root, sales))
	check(amount("1"), 2)
	require.NoError(t, refresh(f.root, amount("10")))

	done := make(chan error, 1)
	go func() {
		done <- f.manager.RefreshResult(f.owner, dir, f.root, sales)
	}()

	require.Eventually(t, func() bool {
		return f.collector.calls.Load() == 3
	}, 5*time.Second, time.Millisecond)
	check(sales, 2)

	f.collector.release <- nil

	require.NoError(t, <-done)
	check(sales, 4)
	check(amount("10"), 12)
	missing(f.root, amount("20"))
	require.EqualValues(t, 3, f.collector.calls.Load())

	// Отложенное ограничение отвергает уже выполненный INSERT при COMMIT.
	f.exec(
		`create function reject_write() returns trigger language plpgsql as $$
		begin raise exception 'reject result'; end $$;
		create constraint trigger reject_write after insert on dataset_results
		deferrable initially deferred for each row execute procedure reject_write()`,
	)
	require.ErrorContains(t, refresh(f.root, sales), "reject result")
	f.exec("drop trigger reject_write on dataset_results")

	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 3)
	check(sales, 4)

	require.NoError(t, refresh(f.child, orders))

	direct, err := f.manager.StoredResult(f.viewer, dir, f.child, orders)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(5)}}, direct.Rows)
	f.exec("update dataset_connections set approved=false")
	missing(f.child, orders)
	missing(f.root, sales)
	f.exec("update dataset_connections set approved=true")
	check(sales, 4)

	f.exec(
		`insert into dataset_versions(dataset_id,version,name,description,definition)
		select dataset_id,2,name,description,definition from dataset_versions where dataset_id=$1`,
		f.root,
	)
	missing(f.root, sales)

	version := 1

	sales.Version = &version
	check(sales, 4)
	f.exec("delete from dataset_grants where dataset_id=$1", f.child)
	missing(f.root, sales)
	f.exec(
		"insert into dataset_grants(dataset_id,account_id,level) values($1,$2,'use')",
		f.child,
		accessActor(f.viewer),
	)
	check(sales, 4)
	f.publish(f.child, 2, ordersGraph)
	missing(f.root, sales)
	require.EqualValues(t, 5, f.collector.calls.Load())
}

func TestPostgresDatasetResultMismatch(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	dir := t.TempDir()
	query := DatasetQuery{Table: "sales"}

	for range 2 {
		f.collector.release <- nil

		require.NoError(t, f.manager.RefreshResult(f.owner, dir, f.root, query))
	}

	var current, previous string

	err := f.manager.pool.QueryRow(f.owner, `select file_id::text, lag(file_id::text) over (order by id)
		from dataset_results order by id desc limit 1`).
		Scan(&current, &previous)
	require.NoError(t, err)
	require.NoError(
		t,
		os.Rename(
			filepath.Join(dir, previous+".parquet"),
			filepath.Join(dir, current+".parquet"),
		),
	)

	got, err := f.manager.StoredResult(f.viewer, dir, f.root, query)
	require.ErrorContains(t, err, "checksum")
	require.Empty(t, got)
}

func TestPostgresReportDatasetSource(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	owner := localAccountContext(t, pool, auth.RoleEditor)
	id := uuid.New()
	_, err := pool.Exec(
		t.Context(),
		"insert into datasets(id,owner_id,name,description,draft) values($1,$2,'sales','','{}')",
		id,
		accessActor(owner),
	)
	require.NoError(t, err)

	for version := 1; version <= 2; version++ {
		definition := fmt.Sprintf(`{"schema_version":2,"parameters":[
			{"name":"amount","type":"integer","required":true},
			{"name":"extra","type":"integer","default":0},
			{"name":"factor","type":"integer","default":%d},
			{"name":"day","type":"date","required":true}],
			"nodes":[{"id":"sales","component":"xf.sql","properties":{"sql":"select amount * factor + extra as total from _params where day = DATE '2025-01-02'"}}],
			"outputs":[{"node":"sales","table":"sales","columns":[{"name":"total","type":"integer"}]}]}`, version)

		_, err = pool.Exec(
			t.Context(),
			"insert into dataset_versions(dataset_id,version,name,description,definition) values($1,$2,'sales','',$3)",
			id,
			version,
			definition,
		)
		require.NoError(t, err)
	}

	runner, err := pipeline.New(pipeline.Config{
		Workdir:           t.TempDir(),
		DuckDB:            duck.Config{Threads: 1},
		SourceParallelism: 1,
	}, nil)
	require.NoError(t, err)

	manager := NewDatasetManager(
		pool,
		slog.Default(),
		runner,
		store.RunSnapshots{Location: time.UTC},
		10*time.Second,
		t.TempDir(),
	)

	runner.ReadDataset = manager.ReadDataset

	source := func(name, version string) dsl.Node {
		return dsl.Node{
			ID:        name,
			Component: dsl.DatasetSource,
			Output:    name + "_out",
			Properties: []byte(
				fmt.Sprintf(
					`{"dataset_id":%q,"table":"sales",%s"references":{"amount":"n","day":"date_param"},"constants":{"extra":3}}`,
					id,
					version,
				),
			),
		}
	}
	snap := pipeline.Snapshot{
		RunID:        uuid.New(),
		DatasetActor: accessActor(owner).Bytes,
		DSL: dsl.Report{
			Parameters: []params.Decl{
				{Name: "n", Type: params.TypeInteger},
				{Name: "date_param", Type: params.TypeDate},
			},
			Nodes: []dsl.Node{
				source("latest", ""),
				source("pinned", `"version":1,`),
				{
					ID:        "sink",
					Component: "snk.report",
					Inputs:    []string{"latest", "pinned"},
					Properties: []byte(
						`{"title":"Отчёт","formats":["text"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"title","type":"heading","w":12,"text":"Отчёт"}]}]}}`,
					),
				},
			},
		},
		Params: params.Snapshot{
			Values: params.Values{
				"n":          int64(10),
				"date_param": time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC),
			},
		},
	}
	require.NoError(t, snap.LoadDependencies(t.Context(), nil, nil))

	run, err := runner.Run(t.Context(), snap)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(23)}}, run.FinalTables["latest_out"].Rows)
	require.Equal(t, [][]any{{int64(13)}}, run.FinalTables["pinned_out"].Rows)

	snap.DSL.Nodes[1] = source("pinned", `"version":99,`)

	preview, err := runner.Preview(t.Context(), snap, "latest")
	require.NoError(t, err)
	require.Equal(t, run.FinalTables["latest_out"].Rows, preview.Tables[0].Rows)

	snap.DatasetActor = uuid.Nil
	_, err = runner.Preview(owner, snap, "latest")
	require.ErrorIs(t, err, models.ErrNotFound)
}
