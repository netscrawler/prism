package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"prism/internal/artifact"
	"prism/internal/db/sqlcgen"
	"prism/internal/store"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDatasetJournal(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager
	f.publishCached(f.child, lastSuccessCache)

	var events []string

	m.notify = func(_ context.Context, _ uuid.UUID, event string) error {
		events = append(events, event)

		return errors.New("delivery unavailable")
	}

	query := DatasetQuery{Table: "orders"}
	first, err := m.beginDataset(f.owner, f.child, query)
	require.NoError(t, err)

	second, err := m.beginDataset(f.viewer, f.child, query)
	require.NoError(t, err)

	f.collector.release <- nil

	for _, run := range []datasetRun{first, second} {
		_, err = m.waitDataset(f.owner, run)
		require.NoError(t, err)
	}

	_, err = m.Query(f.viewer, f.child, query)
	require.NoError(t, err)
	f.exec("update dataset_results set created_at=now()-interval '61 seconds'")

	f.collector.release <- errors.New("secret")

	old, err := m.Query(f.viewer, f.child, query)
	require.NoError(t, err)
	require.NotEmpty(t, old.Warning)
	m.runDatasetTick(f.owner, time.Now())
	require.Equal(t, []string{"failed"}, events)

	journal := store.NewRunStore(m.pool, time.Hour)
	filter := sqlcgen.ListRunJournalParams{
		AccountID:  accessActor(f.owner),
		Kind:       new("dataset"),
		PageSize:   10,
		Privileged: true,
	}
	entries, total, err := journal.Journal(f.owner, filter)
	require.NoError(t, err)
	require.Equal(t, 2, total)
	require.Len(t, entries, 2)

	entry := entries[0]
	require.Equal(t, f.child, *entry.DatasetID)
	require.EqualValues(t, 2, *entry.DatasetVersion)
	require.Equal(t, "dataset_failed", *entry.ErrorCode)
	require.Equal(t, "dataset", entry.Mode)
	require.Nil(t, entry.ReportID)

	filter.RunID = accessUUID(entry.ID)
	filter.AccountID = accessActor(f.viewer)
	filter.Privileged = false

	f.exec(
		"update dataset_grants set level='view' where dataset_id=$1",
		f.child,
	)

	_, total, err = journal.Journal(f.viewer, filter)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	f.exec("update dataset_grants set level='use' where dataset_id=$1", f.child)

	for range 2 {
		_, total, err = journal.Journal(f.viewer, filter)
		require.NoError(t, err)
		require.Zero(t, total)

		filter.RunID.Valid = false
	}

	// Более ранний запуск завершился ошибкой после нового.
	m.recordDataset(
		f.owner,
		f.child,
		2,
		first.key(),
		time.Now().Add(-time.Hour),
		errors.New("late failure"),
	)

	for range 2 {
		m.runDatasetTick(f.owner, time.Now().Add(time.Hour))
	}

	require.Equal(t, []string{"failed", "failed", "stale"}, events)

	for range 2 {
		f.collector.release <- nil

		_, err = m.Query(f.viewer, f.child, query)
		require.NoError(t, err)
		f.exec(
			"update dataset_results set created_at=now()-interval '61 seconds'",
		)
	}

	require.Equal(t, []string{"failed", "failed", "stale", "recovered"}, events)
}

func TestPostgresDatasetJournalLimits(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager

	var events []string

	m.notify = func(_ context.Context, id uuid.UUID, event string) error {
		if id == f.root {
			events = append(events, event)
		}

		return nil
	}

	f.materialize(
		2,
		`{"cron":"* * * * *","combinations":[{}],"on_error":"last_success","max_age_seconds":60}`,
	)

	m.maxBytes = 1

	f.collector.release <- nil

	require.ErrorIs(t, m.Refresh(f.owner, f.root), artifact.ErrStorageFull)
	require.Equal(t, []string{"failed", "quota"}, events)

	m.maxBytes = 0

	f.collector.release <- nil

	m.runDatasetTick(
		f.owner,
		time.Now().Truncate(time.Minute).Add(2*time.Minute),
	)
	require.Equal(t, []string{"failed", "quota", "recovered"}, events)

	var count int

	require.NoError(
		t,
		m.pool.QueryRow(f.owner, "select count(*) from runs where dataset_id=$1", f.root).
			Scan(&count),
	)
	require.Equal(t, 2, count)

	q := DatasetQuery{Table: "sales"}
	history, err := m.ResultHistory(f.owner, f.root, q)
	require.NoError(t, err)
	require.Len(t, history, 1)

	m.maxBytes = 1
	require.ErrorIs(
		t,
		m.RestoreResult(f.owner, f.root, q, history[0].ID),
		artifact.ErrStorageFull,
	)
	require.Equal(t, []string{"failed", "quota", "recovered", "quota"}, events)

	events = nil
	m.maxBytes = 0

	f.exec("update dataset_results set created_at=now()-interval '61 seconds'")
	f.exec("update dataset_connections set approved=false")

	tick := time.Now().Truncate(time.Minute).Add(3 * time.Minute)
	m.runDatasetTick(f.owner, tick)
	require.Equal(t, []string{"failed"}, events)
	m.runDatasetTick(f.owner, tick)
	require.Equal(t, []string{"failed", "stale"}, events)
	f.exec("update dataset_connections set approved=true")

	events = nil
	m.timeout = time.Second
	require.Error(t, m.Refresh(f.owner, f.root))
	require.Equal(
		t,
		[]string{"failed", "timeout"},
		events,
	)
}

func TestPostgresDatasetJournalSchema(t *testing.T) {
	t.Parallel()

	f := newDatasetQueryFixture(t)
	m := f.manager

	var events []string

	m.notify = func(_ context.Context, _ uuid.UUID, event string) error {
		events = append(events, event)

		return nil
	}

	publish := func(graph string) {
		t.Helper()
		f.exec("update datasets set draft=$2 where id=$1", f.child, graph)

		_, revision, err := m.Draft(f.owner, f.child)
		require.NoError(t, err)

		_, err = m.Publish(f.owner, f.child, revision, nil)
		require.NoError(t, err)
	}
	publish(ordersGraph)
	require.Empty(t, events)
	publish(
		strings.Replace(
			ordersGraph,
			`"type":"integer"}`,
			`"type":"integer"},{"name":"amount","type":"integer"}`,
			1,
		),
	)
	require.Equal(t, []string{"schema_changed"}, events)
}
