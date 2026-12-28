package store

import (
	"testing"
	"time"

	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/runqueue"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSourceSampleBinding(t *testing.T) {
	t.Parallel()

	owner := uuid.New()
	snap := runqueue.Snapshot{
		PreviewNode: "orders",
		Sample: &runqueue.SourceSample{
			Mode:      "auto",
			SessionID: uuid.New(),
			DraftID:   uuid.New(),
		},
		Connections: []runqueue.ConnectionStamp{{Name: "jira"}},
		Params:      []byte(`{"team":1}`),
	}
	node := dsl.Node{
		ID:         "orders",
		Component:  "src.jira",
		Properties: []byte(`{"card_uuid":"open"}`),
	}
	fingerprint := func() [32]byte {
		t.Helper()
		require.NoError(t, bindSourceSample(snap, []dsl.Node{node}, owner))
		require.Equal(t, owner, snap.Sample.AccountID)

		return snap.Sample.Fingerprint
	}
	previous := fingerprint()

	snap.RunTime = time.Now()

	require.Equal(t, previous, fingerprint())

	for _, change := range []func(){
		func() { snap.ReportID = uuid.New() },
		func() { snap.Connections[0].Revision++ },
		func() { snap.Secrets = map[string]runqueue.DependencyStamp{"token": {Revision: 2}} },
		func() { snap.Params = []byte(`{"team":2}`) },
		func() { snap.Period = &models.ResolvedPeriod{From: time.Now()} },
		func() { node.Output = "other" },
		func() { node.Properties = []byte(`{"card_uuid":"closed"}`) },
	} {
		change()

		next := fingerprint()
		require.NotEqual(t, previous, next)

		previous = next
	}
}

// @D08 № 051/2.
func TestBindSampleInputs(t *testing.T) {
	owner := uuid.New()
	source := dsl.Node{
		ID:        "first",
		Component: "src.http",
		Properties: []byte(
			`{"card_uuid":"https://example.test","secret":"token"}`,
		),
	}
	other := dsl.Node{
		ID:         "second",
		Component:  "src.postgres",
		Connection: "pg",
		Properties: []byte(`{"query":"SELECT 1"}`),
	}
	graph := pipeline.Snapshot{
		DSL: dsl.Report{
			Nodes: []dsl.Node{
				source,
				other,
				{
					ID:        "result",
					Component: "xf.sql",
					Inputs:    []string{"first", "second"},
				},
			},
		},
		Connections: []connection.Entry{
			{Name: "pg", Kind: connection.Postgres, Revision: 3},
		},
	}
	snap := runqueue.Snapshot{
		PreviewNode: "result",
		Sample: &runqueue.SourceSample{
			SessionID: uuid.New(),
			DraftID:   uuid.New(),
		},
		SampleRuns: map[string]uuid.UUID{
			"first":  uuid.New(),
			"second": uuid.New(),
		},
		Secrets: map[string]runqueue.DependencyStamp{
			"token": {Revision: 2},
		},
	}
	bind := func() map[string]runqueue.SampleInput {
		t.Helper()

		result, err := bindSampleInputs(t.Context(), snap, &graph, owner)
		require.NoError(t, err)

		return result
	}
	initial := bind()
	require.Len(t, initial, 2)
	require.Equal(t, snap.SampleRuns["first"], initial["first"].RunID)
	require.Equal(t, owner, initial["second"].Scope.AccountID)

	capture := snap

	capture.PreviewNode = source.ID
	capture.SampleRuns = nil
	capture.Connections = []runqueue.ConnectionStamp{}
	require.NoError(t, bindSourceSample(capture, []dsl.Node{source}, owner))
	require.Equal(t, *capture.Sample, initial["first"].Scope)

	graph.Connections[0].Revision++

	revised := bind()
	require.Equal(t, initial["first"], revised["first"])
	require.NotEqual(t, initial["second"], revised["second"])

	snap.Secrets["token"] = runqueue.DependencyStamp{Revision: 3}

	changed := bind()
	require.Equal(t, changed["second"], revised["second"])
	require.NotEqual(t, changed["first"], revised["first"])
}
