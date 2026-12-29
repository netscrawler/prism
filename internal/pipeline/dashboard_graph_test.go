package pipeline_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"prism/internal/collector"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestDashboardGraph(t *testing.T) {
	t.Parallel()

	var calls, failures atomic.Int32

	r := runner(
		t,
		pipeline.Config{Workdir: t.TempDir()},
		map[string]collector.SourceFetcher{
			"src.http": fakeSource(
				func(ctx context.Context, req collector.SourceRequest) (*table.Table, error) {
					if req.CardUUID == "https://failed.test/" {
						failures.Add(1)

						<-ctx.Done()

						return nil, ctx.Err()
					}

					calls.Add(1)

					return numbered(1), nil
				},
			),
		},
	)
	snap := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		httpSource("orders", "orders"),
		sqlNode("bad", "", "SELECT missing FROM orders", "orders"),
		sqlNode("ignored", "", "SELECT 42 AS value", "bad"),
		sqlNode("first", "", "SELECT value + 1 AS value FROM orders", "orders"),
		sqlNode(
			"second",
			"",
			"SELECT value + 2 AS value FROM orders",
			"orders",
		),
		{
			ID:         "failed",
			Component:  "src.http",
			Properties: []byte(`{"card_uuid":"https://failed.test/"}`),
		},
		{ID: "child", Component: dsl.DatasetSource},
		sqlNode("missing", "", "SELECT 42 AS value", "child"),
		httpSource("unused", "unused"),
	}}}
	targets := []string{
		"ignored",
		"first",
		"second",
		"first",
		"failed",
		"missing",
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	result, err := r.RunDashboardGraph(
		ctx,
		snap,
		targets,
		nil,
		250*time.Millisecond,
	)
	require.NoError(t, err)
	require.EqualValues(t, 1, calls.Load())
	require.EqualValues(t, 1, failures.Load())
	require.Equal(t, numbered(2), result.Nodes["first"].Tables["first"])
	require.Equal(t, numbered(3), result.Nodes["second"].Tables["second"])

	for _, id := range []string{"bad", "ignored", "failed", "child", "missing"} {
		require.Equal(t, pipeline.Failed, result.Nodes[id].Status, id)
		require.Empty(t, result.Nodes[id].Tables)
	}

	require.Equal(t, pipeline.Pruned, result.Nodes["unused"].Status)
}

func TestDashboardGraphChecks(t *testing.T) {
	t.Parallel()

	snap := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		{ID: "orders", Component: dsl.DatasetSource},
		{
			ID:         "check",
			Component:  "qa.assert",
			Inputs:     []string{"orders"},
			Properties: []byte(`{"sql":"SELECT value < 0 AS ok FROM orders"}`),
		},
	}}}
	targets := []string{"orders"}
	ids, err := snap.LoadDashboardDependencies(t.Context(), nil, nil, targets)
	require.NoError(t, err)
	require.Equal(t, []string{"orders"}, ids)

	r := checkRunner(t)

	_, err = r.RunDashboardGraph(
		t.Context(),
		snap,
		targets,
		map[string]*table.Table{"orders": numbered(1)},
		time.Second,
	)
	require.ErrorContains(t, err, "assertion_failed")

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err = r.RunDashboardGraph(ctx, snap, targets, nil, time.Second)
	require.ErrorIs(t, err, context.Canceled)
}
