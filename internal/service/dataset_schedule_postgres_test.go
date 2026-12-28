package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetSchedule(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	ctx := t.Context()

	m.snapshots.Location = time.FixedZone("MSK", 3*60*60)

	tick := time.Now().UTC().AddDate(0, 0, 1).Truncate(24 * time.Hour)

	f.materialize(2, `{"cron":"0 3 * * *","combinations":[{}]}`)

	m.runDatasetTick(ctx, tick.Add(-time.Minute))
	require.Zero(t, f.collector.calls.Load())

	f.collector.release <- nil

	m.runDatasetTick(ctx, tick)

	result, err := m.Query(f.viewer, f.root, DatasetQuery{Table: "sales"})
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(2)}}, result.Rows)

	f.collector.release <- nil

	m.runDatasetTick(ctx, tick)
	require.EqualValues(t, 1, f.collector.calls.Load())

	f.exec("update datasets set archived=true where id=$1", f.root)
	m.runDatasetTick(ctx, tick.AddDate(0, 0, 1))
	f.exec("update datasets set archived=false where id=$1", f.root)
	f.materialize(3, `{"combinations":[{}]}`)
	m.runDatasetTick(ctx, tick.AddDate(0, 0, 2))
	require.EqualValues(t, 1, f.collector.calls.Load())
}
