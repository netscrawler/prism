package pipeline_test

import (
	"context"
	"testing"

	"prism/internal/collector"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestRunDataset(t *testing.T) {
	t.Parallel()

	r := runner(
		t,
		pipeline.Config{Workdir: t.TempDir(), SourceParallelism: 1},
		nil,
	)
	snap := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		{ID: "child", Component: dsl.DatasetSource, Output: "orders"},
		sqlNode("inc", "", "SELECT value + 1 AS value FROM orders", "child"),
		{
			ID:        "split",
			Component: "xf.lua",
			Inputs:    []string{"inc"},
			Properties: []byte(
				`{"script":"return {top = inputs.inc, rest = {{value = 0}}}","outputs":[{"name":"top"},{"name":"rest"}]}`,
			),
		},
		{ID: "other", Component: dsl.DatasetSource},
		{ID: "unused", Component: "src.postgres", Connection: "other"},
	}}}
	out := dsl.DatasetOutput{
		Node:    "split",
		Table:   "top",
		Columns: numbered(8).Columns,
	}
	ids, err := snap.LoadDatasetDependencies(t.Context(), nil, nil, out)
	require.NoError(t, err)
	require.Equal(t, []string{"child"}, ids)

	inputs := map[string]*table.Table{"child": numbered(7)}
	data, err := r.RunDataset(t.Context(), snap, out, inputs)
	require.NoError(t, err)
	require.Equal(t, numbered(8), data)

	_, err = r.RunDataset(t.Context(), snap, out, nil)
	require.Error(t, err)

	out.Columns[0].Name = "unexpected"
	_, err = r.RunDataset(t.Context(), snap, out, inputs)
	require.Error(t, err)
}

func TestRunDatasetChecks(t *testing.T) {
	t.Parallel()

	snap := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		sqlNode("orders", "", "SELECT 42 AS id"),
		{
			ID: "check", Component: "qa.assert", Inputs: []string{"orders"},
			Properties: []byte(`{"sql":"SELECT id < 0 AS ok FROM orders"}`),
		},
	}}}
	out := dsl.DatasetOutput{Node: "orders", Table: "orders"}
	data, err := checkRunner(t).RunDataset(t.Context(), snap, out, nil)
	require.ErrorContains(t, err, "assertion_failed")
	require.Nil(t, data)
}

func TestRunDatasetRedactsSourceCredentials(t *testing.T) {
	t.Parallel()

	const token = "private-token"

	fetch := fakeSource(
		func(context.Context, collector.SourceRequest) (*table.Table, error) {
			return &table.Table{
				Columns: []table.Column{{Name: "echo", Type: table.String}},
				Rows:    [][]any{{"echo " + token}},
			}, nil
		},
	)
	r := runner(
		t,
		pipeline.Config{},
		map[string]collector.SourceFetcher{"src.http": fetch},
	)
	source := httpSource("src", "orders")

	source.Properties = []byte(
		`{"card_uuid":"https://example.test/","secret":"auth"}`,
	)

	snap := pipeline.Snapshot{
		DSL:     dsl.Report{Nodes: []dsl.Node{source}},
		Secrets: map[string]collector.SourceSecret{"auth": {Value: token}},
	}
	out := dsl.DatasetOutput{
		Node: "src", Table: "orders",
		Columns: []table.Column{{Name: "echo", Type: table.String}},
	}
	data, err := r.RunDataset(t.Context(), snap, out, nil)
	require.NoError(t, err)
	require.NotContains(t, data.Rows[0][0], token)
}
