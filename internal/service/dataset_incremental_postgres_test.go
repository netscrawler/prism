package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"prism/internal/auth"
	"prism/internal/collector"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetIncrementalAppend(t *testing.T) {
	testDatasetStorage(t, testIncrementalAppend)
}

func testIncrementalAppend(t *testing.T, f datasetQueryFixture) {
	t.Helper()

	m := f.manager
	f.publish(f.root, 2, fmt.Sprintf(`{
		"schema_version":2,"parameters":[{"name":"amount","type":"integer","default":1}],
		"materialization":{"combinations":[{},{"amount":10}],"on_error":"last_success","max_age_seconds":60,
			"incremental":{"sales":{"mode":"append","cursor":"total"}}},
		"nodes":[{"id":"nested","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}},
			{"id":"sales","component":"xf.sql","inputs":["nested"],
			 "properties":{"sql":"select id + coalesce(_params.last_value, amount) as total from nested, _params"}}],
		"outputs":[{"node":"sales","table":"sales","columns":[{"name":"total","type":"integer"}]}]}`, f.child))

	refresh := func() error {
		f.collector.release <- nil

		f.collector.release <- nil

		return m.Refresh(f.owner, f.root)
	}
	check := func(amount string, stale bool, totals ...int64) {
		t.Helper()

		got, err := m.Query(f.viewer, f.root, DatasetQuery{
			Table: "sales",
			Params: map[string]json.RawMessage{
				"amount": json.RawMessage(amount),
			},
		})
		require.NoError(t, err)
		require.Equal(t, stale, got.Warning != "")

		want := make([][]any, 0, len(totals))

		for _, total := range totals {
			want = append(want, []any{total})
		}

		require.Equal(t, want, got.Rows)
	}

	require.ErrorIs(t, m.Refresh(f.viewer, f.root), auth.ErrPermissionDenied)
	require.NoError(t, refresh())
	f.exec(
		"update connections set revision=revision+1, properties=properties || '{\"statement_timeout\":1000000000}'::jsonb where name='warehouse'",
	)
	check("1", false, 2)
	check("10", false, 12)

	// Только первая комбинация не может записать новую позицию.
	f.exec(
		"alter table dataset_results add constraint reject_five check(last_value <> '5'::jsonb)",
	)
	require.ErrorContains(t, refresh(), "reject_five")
	check("1", true, 2)
	check("10", false, 12, 16)

	f.exec("alter table dataset_results drop constraint reject_five")
	require.NoError(t, refresh())
	check("1", false, 2, 7)
	check("10", false, 12, 16, 22)

	q := DatasetQuery{Table: "sales"}
	history, err := m.ResultHistory(f.owner, f.root, q)
	require.NoError(t, err)
	require.Len(t, history, 2)

	other := DatasetQuery{
		Table:  "sales",
		Params: map[string]json.RawMessage{"amount": json.RawMessage("10")},
	}
	require.ErrorIs(
		t,
		m.RestoreResult(f.owner, f.root, other, history[1].ID),
		models.ErrNotFound,
	)
	require.NoError(t, m.RestoreResult(f.owner, f.root, q, history[1].ID))
	check("1", false, 2)
	check("10", false, 12, 16, 22)
	require.NoError(t, refresh())
	check("1", false, 2, 9)
}

func TestPostgresDatasetIncrementalUpsert(t *testing.T) {
	testDatasetStorage(t, testIncrementalUpsert)
}

func testIncrementalUpsert(t *testing.T, f datasetQueryFixture) {
	t.Helper()
	f.publish(f.root, 2, fmt.Sprintf(`{
		"schema_version":2,"retention":{"max_versions":3},
		"materialization":{"combinations":[{}],"incremental":{"sales":{"mode":"upsert","cursor":"total","key":"item"}}},
		"nodes":[{"id":"nested","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}},
			{"id":"sales","component":"xf.sql","inputs":["nested"],
			 "properties":{"sql":"select id %% 2 as item, coalesce(_params.last_value, 0) + id as total from nested, _params"}}],
		"outputs":[{"node":"sales","table":"sales","columns":[{"name":"item","type":"integer"},{"name":"total","type":"integer"}]}]}`, f.child))

	for range 3 {
		f.collector.release <- nil

		require.NoError(t, f.manager.Refresh(f.owner, f.root))
	}

	got, err := f.manager.Query(f.viewer, f.root, DatasetQuery{Table: "sales"})
	require.NoError(t, err)
	require.ElementsMatch(
		t,
		[][]any{{int64(1), int64(6)}, {int64(0), int64(3)}},
		got.Rows,
	)

	m := f.manager
	q := DatasetQuery{Table: "sales"}
	history, err := m.ResultHistory(f.owner, f.root, q)
	require.NoError(t, err)
	require.Len(t, history, 3)

	// Порция уже прочитала позицию 6. Восстановление вытесняет первую версию из истории.
	done := make(chan error, 1)
	go func() { done <- m.Refresh(f.owner, f.root) }()

	require.Eventually(
		t,
		func() bool { return f.collector.calls.Load() == 4 },
		5*time.Second,
		time.Millisecond,
	)
	require.NoError(t, m.RestoreResult(f.owner, f.root, q, history[2].ID))

	f.collector.release <- nil

	require.Error(t, <-done)

	f.collector.release <- nil

	require.NoError(t, m.Refresh(f.owner, f.root))

	got, err = m.Query(f.viewer, f.root, q)
	require.NoError(t, err)
	require.ElementsMatch(t, [][]any{{int64(1), int64(6)}}, got.Rows)
}

func TestPostgresDatasetIncrementalOverlap(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	f.materialize(
		2,
		`{"combinations":[{}],"incremental":{"sales":{"mode":"append","cursor":"total"}}}`,
	)

	// У двух процессов независимые очереди источников и общее хранилище.
	slow := &datasetCollector{release: make(chan error, 1)}
	runner, err := pipeline.New(
		pipeline.Config{Workdir: t.TempDir(), DuckDB: duck.Config{Threads: 1}},
		map[string]collector.SourceFetcher{"src.postgres": slow},
	)
	require.NoError(t, err)

	other := NewDatasetManager(
		m.pool,
		m.log,
		runner,
		m.snapshots,
		m.timeout,
		filepath.Dir(m.resultDir),
	)
	done := make(chan error, 1)

	for i, failure := range []error{nil, errors.New("source failed")} {
		go func() { done <- other.Refresh(f.owner, f.root) }()

		require.Eventually(t, func() bool {
			return int(slow.calls.Load()) == i+1
		}, 5*time.Second, time.Millisecond)

		f.collector.release <- nil

		require.NoError(t, m.Refresh(f.owner, f.root))

		slow.release <- failure

		require.Error(t, <-done)

		got, queryErr := m.Query(f.viewer, f.root, DatasetQuery{Table: "sales"})
		require.NoError(t, queryErr)
		require.Empty(t, got.Warning)
		require.Equal(t, [][]any{{int64(2)}, {int64(3)}}[:i+1], got.Rows)
	}

	var count int

	require.NoError(
		t,
		m.pool.QueryRow(f.owner, "select count(*) from dataset_results").
			Scan(&count),
	)
	require.Equal(t, 2, count)

	// Медленный справочник не должен блокировать более свежую публикацию данных.
	f.materialize(3, fmt.Sprintf(
		`{"dataset":{"dataset_id":%q,"table":"orders","columns":{"amount":"id"}},
		"incremental":{"sales":{"mode":"append","cursor":"total"}}}`,
		f.child,
	))

	go func() { done <- other.Refresh(f.owner, f.root) }()

	require.Eventually(t, func() bool {
		return slow.calls.Load() == 3
	}, 5*time.Second, time.Millisecond)

	f.collector.release <- nil

	f.collector.release <- nil

	require.NoError(t, m.Refresh(f.owner, f.root))

	slow.release <- errors.New("dictionary failed")

	require.Error(t, <-done)

	got, err := m.Query(f.owner, f.root, DatasetQuery{
		Table:  "sales",
		Params: map[string]json.RawMessage{"amount": json.RawMessage("3")},
	})
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(7)}}, got.Rows)
}

func TestPostgresDatasetIncrementalDate(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	f.publish(f.root, 2, fmt.Sprintf(`{
		"schema_version":2,
		"materialization":{"combinations":[{}],"incremental":{"sales":{"mode":"append","cursor":"day"}}},
		"nodes":[{"id":"nested","component":"src.dataset","properties":{"dataset_id":%q,"table":"orders"}},
			{"id":"sales","component":"xf.sql","inputs":["nested"],
			 "properties":{"sql":"select coalesce(_params.last_value, date '2026-12-01') + 1 as day from nested, _params where id <> 3"}}],
		"outputs":[{"node":"sales","table":"sales","columns":[{"name":"day","type":"date"}]}]}`, f.child))

	refresh := func(err error) error {
		f.collector.release <- err

		return f.manager.Refresh(f.owner, f.root)
	}
	read := func() [][]any {
		t.Helper()

		got, err := f.manager.Query(
			f.viewer,
			f.root,
			DatasetQuery{Table: "sales"},
		)
		require.NoError(t, err)
		require.Empty(t, got.Warning)

		return got.Rows
	}

	require.NoError(t, refresh(nil))
	require.Error(t, refresh(errors.New("failed")))
	require.NoError(t, refresh(nil)) // Пустая порция снимает блокировку.

	first := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	require.Equal(t, [][]any{{first}}, read())
	require.NoError(t, refresh(nil))
	require.Equal(t, [][]any{{first}, {first.AddDate(0, 0, 1)}}, read())
}
