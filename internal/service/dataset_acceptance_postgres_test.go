package service

import (
	"errors"
	"fmt"
	"testing"

	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetAcceptance(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager

	const graph = `{"schema_version":2,
 "materialization":{"combinations":[{}],"on_error":"last_success","max_age_seconds":300},
 "nodes":[
  {"id":"source","component":"src.postgres","connection":"pg","properties":{"query":"select 1 as id"}},
  {"id":"orders","component":"xf.sql","inputs":["source"],
   "properties":{"sql":"select region, amount, paid from source cross join (values ('North',%d,true),('North',20,true),('South',40,true),('South',90,false)) as o(region,amount,paid)"}},
  {"id":"sales","component":"xf.sql","inputs":["orders"],
   "properties":{"sql":"select region, sum(amount)::bigint as total from orders where paid group by region"}}],
 "outputs":[
  {"node":"orders","table":"orders","columns":[{"name":"region","type":"string"},{"name":"amount","type":"integer"},{"name":"paid","type":"boolean"}]},
  {"node":"sales","table":"sales","columns":[{"name":"region","type":"string"},{"name":"total","type":"integer"}]}]}`

	f.publish(f.child, 2, fmt.Sprintf(graph, 10))
	f.publish(f.root, 2, fmt.Sprintf(`{"schema_version":2,
 "nodes":[{"id":"sales","component":"src.dataset","properties":{"dataset_id":%q,"table":"sales"}}],
 "outputs":[{"node":"sales","table":"sales","columns":[{"name":"region","type":"string"},{"name":"total","type":"integer"}]}]}`, f.child))

	orders := dsl.Node{
		Component: dsl.DatasetSource,
		Properties: []byte(
			fmt.Sprintf(
				`{"dataset_id":%q,"version":2,"table":"orders"}`,
				f.child,
			),
		),
	}
	sales := dsl.Node{
		Component: dsl.DatasetSource,
		Properties: []byte(
			fmt.Sprintf(`{"dataset_id":%q,"table":"sales"}`, f.root),
		),
	}
	viewer := accessActor(f.viewer).Bytes
	check := func(north int64, wantWarning string) {
		t.Helper()

		got, warning, err := m.ReadDataset(
			t.Context(),
			viewer,
			orders,
			nil,
			nil,
		)
		require.NoError(t, err)
		require.Empty(t, warning)
		require.ElementsMatch(
			t,
			[][]any{
				{"North", int64(10), true},
				{"North", int64(20), true},
				{"South", int64(40), true},
				{"South", int64(90), false},
			},
			got.Rows,
		)

		got, warning, err = m.ReadDataset(t.Context(), viewer, sales, nil, nil)
		require.NoError(t, err)
		require.Equal(t, wantWarning, warning)
		require.ElementsMatch(
			t,
			[][]any{{"North", north}, {"South", int64(40)}},
			got.Rows,
		)
	}
	refresh := func(sourceErr error) error {
		// Каждая выходная таблица обновляется отдельным запуском графа.
		for range 2 {
			f.collector.release <- sourceErr
		}

		return m.Refresh(f.owner, f.child)
	}

	require.NoError(t, refresh(nil))
	check(30, "")

	f.exec(
		"update datasets set draft=$2 where id=$1",
		f.child,
		fmt.Sprintf(graph, 15),
	)

	version, err := m.Publish(f.owner, f.child, 1, nil)
	require.NoError(t, err)
	require.Equal(t, 3, version)
	require.NoError(t, refresh(nil))
	check(35, "")

	require.Error(t, refresh(errors.New("source offline")))
	check(35, pipeline.DatasetStaleWarning)

	f.exec("update dataset_connections set approved=false")

	for _, node := range []dsl.Node{orders, sales} {
		got, warning, err := m.ReadDataset(t.Context(), viewer, node, nil, nil)
		require.ErrorIs(t, err, models.ErrNotFound)
		require.Nil(t, got)
		require.Empty(t, warning)
	}
}
