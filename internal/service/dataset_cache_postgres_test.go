package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/pipeline"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const (
	lastSuccessCache = `{"ttl_seconds":60,"on_error":"last_success","max_age_seconds":300}`
)

func (f datasetQueryFixture) publishCached(id uuid.UUID, policy string) {
	f.exec(
		`insert into dataset_versions(dataset_id,version,name,description,definition)
		select dataset_id,2,name,description,jsonb_set(definition::jsonb,'{cache}',$2::jsonb)
		from dataset_versions where dataset_id=$1 and version=1`,
		id,
		policy,
	)
}

func TestPostgresDatasetCache(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	f.publishCached(f.root, `{"ttl_seconds":60}`)

	sales := DatasetQuery{Table: "sales"}
	other := DatasetQuery{
		Table:  "sales",
		Params: map[string]json.RawMessage{"amount": json.RawMessage("10")},
	}

	dir := m.resultDir

	m.resultDir = ""

	_, err := m.Query(f.owner, f.root, sales)
	require.Error(t, err)
	require.Zero(t, f.collector.calls.Load())

	m.resultDir = dir

	shared := func(total int64) {
		t.Helper()

		first, startErr := m.beginDataset(f.owner, f.root, sales)
		require.NoError(t, startErr)

		second, startErr := m.beginDataset(f.viewer, f.root, sales)
		require.NoError(t, startErr)

		f.collector.release <- nil

		a, waitErr := m.waitDataset(f.owner, first)
		require.NoError(t, waitErr)

		b, waitErr := m.waitDataset(f.viewer, second)
		require.NoError(t, waitErr)
		require.Equal(t, a, b)
		require.Equal(t, [][]any{{total}}, a.Rows)
		require.Empty(t, a.Warning)
	}
	shared(2)
	f.exec(
		"update dataset_results set created_at=clock_timestamp()-interval '60 seconds'",
	)

	f.collector.release <- nil

	second, err := m.Query(f.viewer, f.root, other)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(12)}}, second.Rows)
	shared(4)

	got, err := m.Query(f.owner, f.root, sales)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(4)}}, got.Rows)

	got, err = m.Query(f.viewer, f.root, other)
	require.NoError(t, err)
	require.Equal(t, second, got)
	require.EqualValues(t, 3, f.collector.calls.Load())

	var count int

	require.NoError(
		t,
		m.pool.QueryRow(f.owner, "select count(*) from dataset_results").
			Scan(&count),
	)
	require.Equal(t, 3, count)

	f.exec(
		"update dataset_results set created_at=clock_timestamp()-interval '60 seconds'",
	)

	f.collector.release <- errors.New("source failed")

	got, err = m.Query(f.viewer, f.root, sales)
	require.Error(t, err)
	require.Empty(t, got)

	sales.Version = new(1)
	for _, total := range []int64{6, 7} {
		f.collector.release <- nil

		got, err = m.Query(f.viewer, f.root, sales)
		require.NoError(t, err)
		require.Equal(t, 1, got.Version)
		require.Equal(t, [][]any{{total}}, got.Rows)
	}
}

func TestPostgresDatasetCacheLastSuccess(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	f.publishCached(f.child, lastSuccessCache)
	f.publishCached(f.root, `{"ttl_seconds":60}`)

	orders := DatasetQuery{Table: "orders"}
	sales := DatasetQuery{Table: "sales"}
	failure := errors.New("SECRET")

	f.collector.release <- failure

	got, err := m.Query(f.viewer, f.child, orders)
	require.Error(t, err)
	require.Empty(t, got)

	f.collector.release <- nil

	fresh, err := m.Query(f.owner, f.child, orders)
	require.NoError(t, err)
	require.Empty(t, fresh.Warning)
	f.exec(
		"update dataset_results set created_at=clock_timestamp()-interval '60 seconds'",
	)

	f.collector.release <- failure

	stale, err := m.Query(f.viewer, f.root, sales)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(3)}}, stale.Rows)
	require.NotEmpty(t, stale.Warning)
	require.NotContains(t, stale.Warning, "SECRET")

	_, err = m.StoredResult(f.owner, m.resultDir, f.root, sales)
	require.ErrorIs(t, err, models.ErrNotFound)

	stored, err := m.StoredResult(f.owner, m.resultDir, f.child, orders)
	require.NoError(t, err)
	require.Equal(t, fresh, stored)

	m.runner.ReadDataset = m.ReadDataset

	f.collector.release <- failure

	run, err := m.runner.Run(t.Context(), pipeline.Snapshot{
		DatasetActor: accessActor(f.viewer).Bytes,
		DSL: dsl.Report{Nodes: []dsl.Node{
			{
				ID:        "src",
				Component: dsl.DatasetSource,
				Properties: []byte(
					fmt.Sprintf(`{"dataset_id":%q,"table":"sales"}`, f.root),
				),
			},
			{
				ID:        "sink",
				Component: "snk.report",
				Inputs:    []string{"src"},
				Properties: []byte(
					`{"title":"Отчёт","formats":["text"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"title","type":"heading","w":12,"text":"Отчёт"}]}]}}`,
				),
			},
		}},
	})
	require.NoError(t, err)
	require.Equal(t, pipeline.Warned, run.Nodes["src"].Status)
	require.Equal(t, stale.Warning, run.Nodes["src"].Warning)
	require.Equal(t, stale.Rows, run.Nodes["src"].Tables["src"].Rows)
	require.Equal(t, "dataset_stale", run.Telemetry[0].Code)
	require.Equal(t, stale.Warning, run.Telemetry[0].Message)

	f.collector.release <- nil

	recovered, err := m.Query(f.viewer, f.root, sales)
	require.NoError(t, err)
	require.Empty(t, recovered.Warning)
	require.Equal(t, [][]any{{int64(6)}}, recovered.Rows)

	f.exec(
		"update dataset_results set created_at=clock_timestamp()-interval '300 seconds'",
	)

	f.collector.release <- failure

	got, err = m.Query(f.owner, f.child, orders)
	require.Error(t, err)
	require.Empty(t, got)
}

func TestPostgresDatasetCacheRevoked(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	f.publishCached(f.root, lastSuccessCache)

	sales := DatasetQuery{Table: "sales"}

	f.collector.release <- nil

	fresh, err := m.Query(f.owner, f.root, sales)
	require.NoError(t, err)

	pending, err := m.beginDataset(f.viewer, f.root, sales)
	require.NoError(t, err)
	f.exec("delete from dataset_grants where dataset_id=$1", f.child)

	got, err := m.waitDataset(f.viewer, pending)
	require.ErrorIs(t, err, models.ErrNotFound)
	require.Empty(t, got)
	require.EqualValues(t, 1, f.collector.calls.Load())

	f.exec(
		"update dataset_results set created_at=clock_timestamp()-interval '60 seconds'",
	)

	pending, err = m.beginDataset(f.owner, f.root, sales)
	require.NoError(t, err)
	f.exec("update dataset_connections set approved=false")

	f.collector.release <- errors.New("source failed")

	got, err = m.waitDataset(f.owner, pending)
	require.ErrorIs(t, err, models.ErrNotFound)
	require.Empty(t, got)

	f.exec("update dataset_connections set approved=true")

	f.collector.release <- errors.New("source failed")

	got, err = m.Query(f.owner, f.root, sales)
	require.NoError(t, err)
	require.Equal(t, fresh.Rows, got.Rows)
	require.NotEmpty(t, got.Warning)
}

func TestPostgresDatasetCacheRefreshTimeout(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	f.publishCached(f.child, lastSuccessCache)

	query := DatasetQuery{Table: "orders"}

	f.collector.release <- nil

	fresh, err := f.manager.Query(f.owner, f.child, query)
	require.NoError(t, err)
	f.exec(
		"update dataset_results set created_at=clock_timestamp()-interval '60 seconds'",
	)

	f.manager.timeout = time.Second

	stale, err := f.manager.Query(f.owner, f.child, query)
	require.NoError(t, err)
	require.NotEmpty(t, stale.Warning)
	require.Equal(t, fresh.Rows, stale.Rows)
}

func TestPostgresDatasetCacheSharedChild(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	f.publishCached(f.child, lastSuccessCache)

	m := f.manager

	parent, err := m.beginDataset(f.owner, f.root, DatasetQuery{Table: "sales"})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return f.collector.calls.Load() == 1
	}, 5*time.Second, time.Millisecond)

	direct, err := m.beginDataset(
		f.viewer,
		f.child,
		DatasetQuery{Table: "orders"},
	)
	require.NoError(t, err)
	f.exec("update datasets set archived=true where id=$1", f.root)

	f.collector.release <- nil

	got, err := m.waitDataset(f.viewer, direct)
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(1)}}, got.Rows)
	require.Empty(t, got.Warning)

	_, err = m.waitDataset(f.owner, parent)
	require.ErrorIs(t, err, models.ErrNotFound)
}
