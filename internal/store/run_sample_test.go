package store

import (
	"testing"
	"time"

	"prism/internal/dsl"
	"prism/internal/models"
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
