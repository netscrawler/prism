package pipeline_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/export/table"
	"prism/internal/pipeline"

	"github.com/stretchr/testify/require"
)

type snapshotProvider func(context.Context, connection.Kind, string) (connection.Entry, error)

func (p snapshotProvider) Get(
	ctx context.Context,
	kind connection.Kind,
	name string,
) (connection.Entry, error) {
	return p(ctx, kind, name)
}

type snapshotScripts func(context.Context, string) (string, error)

func (s snapshotScripts) GetByName(
	ctx context.Context,
	name string,
) (string, error) {
	return s(ctx, name)
}

func TestLoadDependenciesFreezesNeededConnectionsAndScripts(t *testing.T) {
	t.Parallel()

	var (
		connections []string
		scripts     []string
	)

	provider := snapshotProvider(
		func(_ context.Context, kind connection.Kind, name string) (connection.Entry, error) {
			connections = append(connections, string(kind)+"/"+name)
			switch {
			case kind == connection.Prometheus && name == "main":
				return connection.Entry{
					Kind:     kind,
					Name:     name,
					Revision: 1,
					Config:   connection.PrometheusConfig{Grafana: "proxy"},
				}, nil

			case kind == connection.Grafana && name == "proxy":
				return connection.Entry{
					Kind:     kind,
					Name:     name,
					Revision: 2,
					Config:   connection.GrafanaConfig{},
				}, nil

			default:
				return connection.Entry{}, connection.ErrNotFound
			}
		},
	)
	loader := snapshotScripts(
		func(_ context.Context, name string) (string, error) {
			scripts = append(scripts, name)

			return `return { a = inputs.a }`, nil
		},
	)
	snapshot := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		{
			ID:         "a",
			Component:  "src.prometheus",
			Connection: "main",
			Properties: []byte(`{"query":"up"}`),
		},
		{
			ID:         "b",
			Component:  "src.prometheus",
			Connection: "main",
			Properties: []byte(`{"query":"up"}`),
		},
		{
			ID:         "unused",
			Component:  "src.prometheus",
			Connection: "missing",
			Properties: []byte(`{"query":"up"}`),
		},
		{
			ID:         "lua1",
			Component:  "xf.lua",
			Inputs:     []string{"a"},
			Properties: []byte(`{"script_name":"copy"}`),
		},
		{
			ID:         "lua2",
			Component:  "xf.lua",
			Inputs:     []string{"lua1"},
			Properties: []byte(`{"script_name":"copy"}`),
		},
		sink("lua2", "b"),
	}}}
	require.NoError(t, snapshot.LoadDependencies(t.Context(), provider, loader))
	require.Equal(t, []string{"prometheus/main", "grafana/proxy"}, connections)
	require.Equal(t, []string{"copy"}, scripts)

	fetcher := fakeSource(
		func(_ context.Context, request collector.SourceRequest) (*table.Table, error) {
			if request.Connection.Revision != 1 ||
				request.Grafana.Revision != 2 {
				return nil, fmt.Errorf(
					"unexpected connection revisions: %d / %d",
					request.Connection.Revision,
					request.Grafana.Revision,
				)
			}

			return numbered(1), nil
		},
	)
	r := runner(
		t,
		pipeline.Config{},
		map[string]collector.SourceFetcher{"src.prometheus": fetcher},
	)
	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.Equal(t, pipeline.Pruned, result.Nodes["unused"].Status)
	require.Equal(t, []string{"prometheus/main", "grafana/proxy"}, connections)
	require.Equal(t, []string{"copy"}, scripts)
}

func TestLoadPreviewDependenciesPrunesUnrelatedBranches(t *testing.T) {
	t.Parallel()

	target := dsl.Node{
		ID: "target", Component: "xf.lua", Inputs: []string{"source"},
		Properties: []byte(`{"script_name":"preview"}`),
	}
	snapshot := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		{
			ID: "source", Component: "src.postgres", Connection: "preview",
			Properties: []byte(`{"query":"SELECT 1"}`),
		},
		{
			ID: "other", Component: "src.postgres", Connection: "other",
			Properties: []byte(`{"query":"SELECT 2"}`),
		},
		target,
		sink("other"),
	}}}

	provider := snapshotProvider(
		func(_ context.Context, kind connection.Kind, name string) (connection.Entry, error) {
			if name != "preview" {
				return connection.Entry{}, connection.ErrNotFound
			}

			return connection.Entry{Kind: kind, Name: name, Revision: 1}, nil
		},
	)
	scripts := snapshotScripts(
		func(_ context.Context, name string) (string, error) {
			require.Equal(t, "preview", name)

			return `return inputs`, nil
		},
	)
	require.NoError(
		t,
		snapshot.LoadPreviewDependencies(
			t.Context(),
			provider,
			scripts,
			target.ID,
		),
	)
	require.Equal(t, []connection.Entry{
		{Kind: connection.Postgres, Name: "preview", Revision: 1},
	}, snapshot.Connections)
	require.Equal(
		t,
		map[string]string{"preview": `return inputs`},
		snapshot.Scripts,
	)
	require.Error(
		t,
		snapshot.LoadPreviewDependencies(
			t.Context(),
			provider,
			scripts,
			"unknown",
		),
	)
}

func TestHTTPDependencyUsesOnlyEffectiveSecret(t *testing.T) {
	t.Parallel()

	provider := connection.NewStaticProvider([]connection.Entry{
		{Kind: connection.HTTP, Name: "host", HTTPSecretName: "linked"},
	})
	for _, tc := range []struct{ props, name string }{
		{`{}`, "linked"},
		{`{"secret":"explicit"}`, "explicit"},
	} {
		snapshot := pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			{
				ID:         "data",
				Component:  "src.http",
				Connection: "host",
				Properties: []byte(tc.props),
			},
			sink("data"),
		}}}
		require.NoError(
			t,
			snapshot.LoadDependencies(t.Context(), provider, nil),
		)
		require.Equal(t, []string{tc.name}, snapshot.SecretNames)

		snapshot.Secrets = map[string]collector.SourceSecret{
			tc.name: {Value: "pinned"},
		}

		fetch := fakeSource(
			func(_ context.Context, req collector.SourceRequest) (*table.Table, error) {
				if req.BoundSecret == nil || req.BoundSecret.Value != "pinned" {
					return nil, errors.New("missing bound secret")
				}

				return numbered(1), nil
			},
		)
		r := runner(
			t,
			pipeline.Config{},
			map[string]collector.SourceFetcher{"src.http": fetch},
		)
		_, err := r.Run(t.Context(), snapshot)
		require.NoError(t, err)
	}
}
