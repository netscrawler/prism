package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"prism/internal/auth"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func (f datasetQueryFixture) materialize(version int, policy string) {
	f.exec(
		`insert into dataset_versions(dataset_id,version,name,description,definition)
 select dataset_id,$2,name,description,jsonb_set(definition::jsonb,'{materialization}',$3::jsonb)
 from dataset_versions where dataset_id=$1 and version=1`,
		f.root,
		version,
		policy,
	)
}

func TestPostgresDatasetMaterialization(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	f.materialize(2, `{"combinations":[{},{"amount":1},{"amount":10}]}`)

	sales := DatasetQuery{Table: "sales"}
	other := DatasetQuery{
		Table:  "sales",
		Params: map[string]json.RawMessage{"amount": json.RawMessage("10")},
	}
	read := func(query DatasetQuery, want int64) {
		t.Helper()

		got, err := m.Query(f.viewer, f.root, query)
		require.NoError(t, err)
		require.Equal(t, [][]any{{want}}, got.Rows)
		require.Empty(t, got.Warning)
	}
	_, err := m.Query(f.viewer, f.root, sales)
	require.ErrorIs(t, err, models.ErrNotFound)
	require.ErrorIs(t, m.Refresh(f.viewer, f.root), auth.ErrPermissionDenied)
	require.Zero(t, f.collector.calls.Load())

	refresh := func(first error) error {
		f.collector.release <- first

		f.collector.release <- nil

		return m.Refresh(f.owner, f.root)
	}
	require.NoError(t, refresh(nil))
	read(sales, 2)
	read(other, 12)
	require.Error(t, refresh(errors.New("failed")))

	_, err = m.Query(f.viewer, f.root, sales)
	require.Error(t, err)
	read(other, 14)
	require.NoError(t, refresh(nil))
	read(sales, 6)
	read(other, 16)
	require.EqualValues(t, 6, f.collector.calls.Load())

	f.materialize(
		3,
		`{"dictionary":{"rows":[{"code":10}],"columns":{"amount":"code"}},"on_error":"last_success","max_age_seconds":60}`,
	)

	f.collector.release <- nil

	require.NoError(t, m.Refresh(f.owner, f.root))
	read(other, 17)

	f.collector.release <- errors.New("failed")

	require.Error(t, m.Refresh(f.owner, f.root))

	got, err := m.Query(f.viewer, f.root, other)
	require.NoError(t, err)
	require.NotEmpty(t, got.Warning)
	require.Equal(t, [][]any{{int64(17)}}, got.Rows)
	f.exec("update dataset_results set created_at=now()-interval '60 seconds'")

	_, err = m.Query(f.viewer, f.root, other)
	require.Error(t, err)
}

func TestPostgresMaterializationSource(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	source := uuid.New()
	f.exec(
		"insert into datasets(id,owner_id,name,description,draft) values($1,$2,'codes','','{}')",
		source,
		accessActor(f.owner),
	)
	f.exec(
		"insert into dataset_connections select $1,id,true from connections where name='pg'",
		source,
	)
	f.publish(source, 1, ordersGraph)
	f.materialize(
		2,
		fmt.Sprintf(
			`{"dataset":{"dataset_id":%q,"table":"orders","columns":{"amount":"id"}}}`,
			source,
		),
	)

	used, err := m.q.DatasetInUse(f.owner, accessUUID(source))
	require.NoError(t, err)
	require.True(t, used)

	for _, amount := range []string{"1", "3"} {
		f.collector.release <- nil

		f.collector.release <- nil

		require.NoError(t, m.Refresh(f.owner, f.root))

		got, readErr := m.Query(
			f.owner,
			f.root,
			DatasetQuery{
				Table: "sales",
				Params: map[string]json.RawMessage{
					"amount": json.RawMessage(amount),
				},
			},
		)
		require.NoError(t, readErr)
		require.Len(t, got.Rows, 1)
	}

	_, err = m.Query(f.viewer, f.root, DatasetQuery{Table: "sales"})
	require.ErrorIs(t, err, models.ErrNotFound)

	f.collector.release <- errors.New("source failed")

	require.Error(t, m.Refresh(f.owner, f.root))

	_, err = m.Query(f.owner, f.root, DatasetQuery{Table: "sales"})
	require.ErrorIs(t, err, models.ErrNotFound)

	f.exec(
		"update dataset_connections set approved=false where dataset_id=$1",
		source,
	)
	require.ErrorIs(t, m.Refresh(f.owner, f.root), models.ErrNotFound)

	_, err = m.Query(f.owner, f.root, DatasetQuery{Table: "sales"})
	require.ErrorIs(t, err, models.ErrNotFound)
	require.EqualValues(t, 5, f.collector.calls.Load())
}

func TestPostgresNestedMaterialization(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	f.exec(
		`insert into dataset_versions(dataset_id,version,name,description,definition)
 select dataset_id,2,name,description,jsonb_set(definition::jsonb,'{materialization}','{"combinations":[{}]}')
 from dataset_versions where dataset_id=$1`,
		f.child,
	)

	f.collector.release <- nil

	require.NoError(t, f.manager.Refresh(f.owner, f.child))

	got, err := f.manager.Query(f.viewer, f.root, DatasetQuery{Table: "sales"})
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(2)}}, got.Rows)
	require.EqualValues(t, 1, f.collector.calls.Load())
}

func TestPostgresMaterializationPublicationAccess(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	target := uuid.New()

	f.exec(
		"update accounts set role='editor' where id=$1",
		accessActor(f.viewer),
	)
	f.exec(
		"insert into datasets(id,owner_id,name,description,draft) values($1,$2,'target','','{}')",
		target,
		accessActor(f.viewer),
	)

	// Редактор видит прямую ссылку, но теряет доступ к вложенному набору.
	draft := DatasetDraft{
		Name: "target",
		Definition: []byte(fmt.Sprintf(`{"schema_version":2,
 "parameters":[{"name":"amount","type":"integer"}],
 "materialization":{"dataset":{"dataset_id":%q,"table":"sales","columns":{"amount":"total"}}},
 "nodes":[{"id":"sales","component":"src.dataset","properties":{"dataset_id":%q,"table":"sales"}}],
 "outputs":[{"node":"sales","table":"sales","columns":[{"name":"total","type":"integer"}]}]}`, f.root, f.root)),
	}
	check := func() error {
		_, _, err := checkPublication(f.viewer, f.manager.q, target, draft)

		return err
	}
	require.NoError(t, check())
	f.exec("delete from dataset_grants where dataset_id=$1", f.child)
	require.Error(t, check())
}
