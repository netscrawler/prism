package store

import (
	"testing"
	"time"

	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestPostgresDashboardMissingDependencies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	q := sqlcgen.New(postgresReportPool(t))
	snap := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		{
			ID:         "orders",
			Component:  "xf.sql",
			Properties: []byte(`{"sql":"select 1 as id"}`),
		},
		{
			ID:         "copy",
			Component:  "xf.lua",
			Inputs:     []string{"orders"},
			Properties: []byte(`{"script_name":"missing"}`),
		},
		{
			ID:        "web",
			Component: "src.http",
			Properties: []byte(
				`{"card_uuid":"https://example.test/","secret":"missing"}`,
			),
		},
	}}}
	targets := []string{"orders", "copy", "web"}
	_, err := (RunSnapshots{}).LoadDashboard(ctx, q, &snap, targets)
	require.NoError(t, err)
	require.NotNil(t, snap.Secrets)

	runner, err := pipeline.New(pipeline.Config{Workdir: t.TempDir()}, nil)
	require.NoError(t, err)

	result, err := runner.RunDashboardGraph(
		ctx,
		snap,
		targets,
		nil,
		time.Second,
	)
	require.NoError(t, err)
	require.Equal(t, pipeline.Succeeded, result.Nodes["orders"].Status)
	require.Equal(t, pipeline.Failed, result.Nodes["copy"].Status)
	require.Equal(t, pipeline.Failed, result.Nodes["web"].Status)
}
