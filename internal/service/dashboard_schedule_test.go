package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"prism/internal/delivery"
	"prism/internal/delivery/guard"
	"prism/internal/models"

	"github.com/stretchr/testify/require"
)

type snapshotShare struct {
	before func()
	files  []models.Data
}

func (s *snapshotShare) Upload(
	ctx context.Context,
	_ string,
	file models.Data,
) error {
	s.before()

	return guard.Attempt(ctx, true, func(context.Context) error {
		s.files = append(s.files, file)

		return nil
	})
}

func TestPostgresDashboardScheduledSnapshot(t *testing.T) {
	t.Parallel()

	const definition = `{"schema_version":2,"nodes":[
 {"id":"orders","component":"src.postgres","connection":"pg","properties":{"query":"select 1"}},
 {"id":"sales","component":"xf.sql","inputs":["orders"],"properties":{"sql":"select * from orders cross join (values ('North',date '2026-01-02','included-row'), ('South',date '2026-01-02','wrong-region'), ('North',date '2026-01-03','wrong-date')) as t(region,day,label)"}}],
 "panels":[{"id":"a","source":{"scope":"shared","node":"sales","table":"sales"}}],"items":[{"panel":"a"}],
 "variables":[{"id":"region","type":"single","scope":"dashboard","column":"region","options":["North","South"]},
 {"id":"period","type":"period","scope":"dashboard","column":"day"}]}`

	f, m, id, input := newDashboardDeliveryFixture(t, definition)
	f.exec(
		"insert into dashboard_sources(dashboard_id,connection_id) select $1,id from connections where name='pg'",
		id,
	)

	input.Snapshot.Values = map[string]json.RawMessage{
		"region": []byte(`"North"`),
		"period": []byte(`["2026-01-01","2026-01-02"]`),
	}

	f.collector.release <- nil

	require.NoError(t, m.SetDelivery(f.owner, id, input))
	f.exec(
		"insert into dashboard_publications(dashboard_id,version,name,description,definition,dataset_ids,author_id) values ($1,2,'current-title','',$2,'{}',$3)",
		id,
		definition,
		accessActor(f.owner),
	)

	ctx := t.Context()
	rows, err := m.q.ListDashboardDeliveries(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 1)

	share := &snapshotShare{before: func() {}}
	dispatcher := delivery.NewDispatcher(
		func(ctx context.Context, r models.Recipient) error {
			_, bounded := ctx.Deadline()
			require.True(t, bounded)
			require.Equal(t, "reports", *r.RemotePath)

			return nil
		},
		nil,
		share,
		nil,
		nil,
	)
	tick := time.Now().Truncate(time.Minute).Add(time.Minute)

	f.collector.release <- nil

	require.NoError(t, m.deliverSnapshot(ctx, dispatcher, rows[0], tick))
	require.NoError(t, m.deliverSnapshot(ctx, dispatcher, rows[0], tick))
	require.Len(t, share.files, 1)

	html := share.files[0].Data.String()
	require.Contains(t, html, "current-title")
	require.Contains(t, html, "included-row")
	require.NotContains(t, html, "wrong-region")
	require.NotContains(t, html, "wrong-date")

	for i, revoke := range []func(){
		func() { f.exec("update accounts set must_change_password=true where id=$1", accessActor(f.owner)) },
		func() { f.exec("update recipients set remote_path='elsewhere' where public_id=$1", input.RecipientID) },
		func() { f.exec("delete from dashboard_sources where dashboard_id=$1", id) },
		func() { require.NoError(t, m.DeleteDelivery(f.owner, id)) },
	} {
		called := false

		share.before = func() { called = true; revoke() }

		f.collector.release <- nil

		tick = tick.Add(time.Minute)
		require.Error(t, m.deliverSnapshot(ctx, dispatcher, rows[0], tick))
		require.True(t, called)
		require.Len(t, share.files, 1)
		require.EqualValues(t, i+3, f.collector.calls.Load())

		f.exec(
			"update accounts set must_change_password=false where id=$1",
			accessActor(f.owner),
		)
		f.exec(
			"update recipients set remote_path='reports' where public_id=$1",
			input.RecipientID,
		)
		f.exec(
			"insert into dashboard_sources(dashboard_id,connection_id) select $1,id from connections where name='pg' on conflict do nothing",
			id,
		)
	}

	require.NoError(
		t,
		m.deliverSnapshot(ctx, dispatcher, rows[0], tick.Add(time.Minute)),
	)
	require.Len(t, share.files, 1)
}
