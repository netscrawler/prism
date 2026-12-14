package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/dsl"
	"support_bot/internal/export/table"
	"support_bot/internal/pipeline"
	"support_bot/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

type fakeSource func(context.Context, collector.SourceRequest) (*table.Table, error)

func (f fakeSource) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	return f(ctx, req)
}

func numbered(value int64) *table.Table {
	return &table.Table{
		Columns: []table.Column{{Name: "value", Type: table.Integer}},
		Rows:    [][]any{{value}},
	}
}

func httpSource(id, output string) dsl.Node {
	return dsl.Node{
		ID: id, Component: "src.http", Output: output,
		Properties: []byte(`{"card_uuid":"https://example.test/","params":{}}`),
	}
}

func sqlNode(id, output, query string, inputs ...string) dsl.Node {
	data, err := json.Marshal(map[string]string{"sql": query})
	if err != nil {
		panic(err)
	}

	return dsl.Node{
		ID:         id,
		Component:  "xf.sql",
		Inputs:     inputs,
		Output:     output,
		Properties: data,
	}
}

func sink(inputs ...string) dsl.Node {
	return dsl.Node{ID: "sink", Component: "snk.report", Inputs: inputs}
}

func runner(
	t *testing.T,
	cfg pipeline.Config,
	fetchers map[string]collector.SourceFetcher,
) *pipeline.Runner {
	t.Helper()

	cfg.DuckDB = duck.Config{Threads: 2}

	r, err := pipeline.New(cfg, fetchers)
	require.NoError(t, err)

	return r
}

func TestRunSQLBranchesAndDeferredNodes(t *testing.T) {
	t.Parallel()

	workdir := t.TempDir()
	calls := atomic.Int32{}
	fetcher := fakeSource(
		func(_ context.Context, req collector.SourceRequest) (*table.Table, error) {
			calls.Add(1)

			switch req.Query {
			case "right":
				return numbered(20), nil
			default:
				return numbered(5), nil
			}
		},
	)
	r := runner(
		t,
		pipeline.Config{Workdir: workdir},
		map[string]collector.SourceFetcher{"src.http": fetcher},
	)

	checkSource := httpSource("check_source", "")

	checkSource.Properties = []byte(
		`{"card_uuid":"https://example.test/","query":"check"}`,
	)

	right := httpSource("right", "__report_node_0")

	right.Properties = []byte(
		`{"card_uuid":"https://example.test/","query":"right"}`,
	)

	result, err := r.Run(
		t.Context(),
		pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			httpSource("left", "__report_node_0"),
			right,
			checkSource,
			httpSource("prune", ""),
			sqlNode(
				"chain",
				"final",
				"SELECT value + 1 AS value, typeof(value) AS original FROM typed",
				"sql_left",
			),
			sqlNode(
				"sql_left",
				"typed",
				"SELECT value::DECIMAL(18,2) AS value FROM __report_node_0",
				"left",
			),
			sqlNode(
				"sql_right",
				"other",
				"SELECT value FROM __report_node_0",
				"right",
			),
			{
				ID:        "check",
				Component: "qa.assert",
				Inputs:    []string{"check_source"},
				Properties: []byte(
					`{"sql":"SELECT value > 0 AS ok FROM check_source"}`,
				),
			},
			{
				ID:        "lua",
				Component: "xf.lua",
				Inputs:    []string{"right"},
				Properties: []byte(
					`{"script":"return {lua = inputs.__report_node_0}"}`,
				),
			},
			sqlNode("after_lua", "", "SELECT * FROM lua", "lua"),
			sink("chain", "sql_right", "after_lua"),
			{
				ID:        "sink_ready",
				Component: "snk.report",
				Inputs:    []string{"chain", "sql_right"},
			},
		}}},
	)
	require.NoError(t, err)
	require.EqualValues(t, 3, calls.Load())
	require.Equal(t, pipeline.Pruned, result.Nodes["prune"].Status)
	require.Equal(t, pipeline.Succeeded, result.Nodes["check"].Status)
	require.Contains(t, result.Nodes["check"].Inputs, "check_source")
	require.Equal(t, pipeline.Succeeded, result.Nodes["lua"].Status)
	require.Equal(t, pipeline.Succeeded, result.Nodes["after_lua"].Status)
	require.Equal(t, pipeline.Deferred, result.Nodes["sink"].Status)
	require.Equal(t, pipeline.Deferred, result.Nodes["sink_ready"].Status)
	require.Equal(
		t,
		[][]any{{6.0, "DECIMAL(18,2)"}},
		result.Nodes["sink_ready"].Inputs["final"].Rows,
	)
	require.Equal(
		t,
		numbered(20).Rows,
		result.Nodes["sink_ready"].Inputs["other"].Rows,
	)

	children, err := os.ReadDir(workdir)
	require.NoError(t, err)
	require.Empty(t, children)
}

func TestRunChoosesFirstReadySQLInDSLOrder(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				return numbered(1), nil
			},
		),
	})

	result, err := r.Run(
		t.Context(),
		pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			sqlNode(
				"early",
				"",
				"SELECT * FROM confidential_missing_relation",
				"ready",
			),
			sqlNode(
				"late",
				"",
				"SELECT * FROM different_missing_relation",
				"source",
			),
			httpSource("source", ""),
			sqlNode("ready", "", "SELECT value FROM source", "source"),
			sink("early", "late"),
		}}},
	)
	require.Error(t, err)

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "sql_failed", failure.Code)
	// late уже готов первым, несмотря на более раннюю позицию early.
	require.Equal(t, "late", failure.NodeID)
	require.NotContains(t, err.Error(), "different_missing_relation")
	require.Equal(t, pipeline.Pending, result.Nodes["ready"].Status)

	result, err = r.Run(
		t.Context(),
		pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			sqlNode(
				"early",
				"",
				"SELECT * FROM confidential_missing_relation",
				"ready",
			),
			httpSource("source", ""),
			sqlNode("ready", "", "SELECT value FROM source", "source"),
			sqlNode(
				"late",
				"",
				"SELECT * FROM different_missing_relation",
				"source",
			),
			sink("early", "late"),
		}}},
	)
	require.ErrorAs(t, err, &failure)
	// После ready ранний узел обгоняет уже готовый late.
	require.Equal(t, "early", failure.NodeID)
	require.Equal(t, pipeline.Succeeded, result.Nodes["ready"].Status)
	require.Equal(t, pipeline.Pending, result.Nodes["late"].Status)
}

func TestRunSourcesParallelAndLimited(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)

	started := make(chan int32, 3)
	release := make(chan struct{})

	var active atomic.Int32

	r := runner(
		t,
		pipeline.Config{SourceParallelism: 2},
		map[string]collector.SourceFetcher{
			"src.http": fakeSource(
				func(ctx context.Context, _ collector.SourceRequest) (*table.Table, error) {
					count := active.Add(1)
					defer active.Add(-1)

					started <- count

					select {
					case <-ctx.Done():
						return nil, ctx.Err()
					case <-release:
						return numbered(1), nil
					}
				},
			),
		},
	)

	done := make(chan error, 1)
	go func() {
		_, err := r.Run(
			ctx,
			pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
				httpSource(
					"a",
					"",
				),
				httpSource("b", ""),
				httpSource("c", ""),
				sink("a", "b", "c"),
			}}},
		)
		done <- err
	}()

	var peak int32

	for range 2 {
		select {
		case count := <-started:
			peak = max(peak, count)
		case <-ctx.Done():
			t.Fatal("two sources did not start in parallel")
		}
	}

	close(release)
	require.NoError(t, <-done)
	require.Len(t, started, 1)
	require.EqualValues(t, 2, max(peak, <-started))
}

func TestRunCancelsOtherSourcesAfterFailure(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)

	waiting := make(chan struct{})
	cancelled := make(chan struct{})
	raw := errors.New(
		"https://example.test/?secret=query-value and response payload",
	)
	fetcher := fakeSource(
		func(ctx context.Context, req collector.SourceRequest) (*table.Table, error) {
			if req.Query == "fail" {
				select {
				case <-waiting:
					return nil, raw
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			}

			close(waiting)
			<-ctx.Done()
			close(cancelled)

			return nil, ctx.Err()
		},
	)

	r := runner(
		t,
		pipeline.Config{},
		map[string]collector.SourceFetcher{"src.http": fetcher},
	)
	failed := httpSource("failed", "")

	failed.Properties = []byte(
		`{"card_uuid":"https://example.test/","query":"fail"}`,
	)

	_, err := r.Run(ctx, pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
		httpSource("waiting", ""), failed, sink("failed", "waiting"),
	}}})

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.ErrorIs(t, err, raw)
	require.Equal(t, "failed", failure.NodeID)
	require.Equal(t, "source_failed", failure.Code)
	require.NotContains(t, err.Error(), "query-value")
	require.NotContains(t, err.Error(), "response payload")
	require.NotContains(t, err.Error(), "https://")

	select {
	case <-cancelled:
	default:
		t.Fatal("waiting source did not observe cancellation")
	}
}

func TestRunUsesAcceptedConnectionsAndCELParams(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)

	from := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	entries := []connection.Entry{
		{Kind: connection.Metabase, Name: "default", Revision: 1},
		{Kind: connection.Jira, Name: "default", Revision: 2},
		{
			Kind:     connection.Prometheus,
			Name:     "proxy",
			Revision: 3,
			Config:   connection.PrometheusConfig{Grafana: "grafana"},
		},
		{Kind: connection.Grafana, Name: "grafana", Revision: 4},
	}
	received := make(chan collector.SourceRequest)
	fetcher := fakeSource(
		func(ctx context.Context, req collector.SourceRequest) (*table.Table, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case received <- req:
				return numbered(req.Connection.Revision), nil
			}
		},
	)
	r := runner(
		t,
		pipeline.Config{SourceParallelism: 1},
		map[string]collector.SourceFetcher{
			"src.metabase":   fetcher,
			"src.jira":       fetcher,
			"src.prometheus": fetcher,
		},
	)
	done := make(chan error, 1)

	go func() {
		_, err := r.Run(ctx, pipeline.Snapshot{
			Connections: entries,
			Period:      pipeline.Period{From: from, To: to},
			Params:      map[string]any{"limit": int64(4)},
			DSL: dsl.Report{UsesPeriod: true, Nodes: []dsl.Node{
				{
					ID:        "m",
					Component: "src.metabase",
					Properties: []byte(
						`{"card_uuid":"17","params":{"limit":"=params.limit + 1","date":"=period_from","end":"=params.period_to","plain":"hello"}}`,
					),
				},
				{
					ID:         "j",
					Component:  "src.jira",
					Properties: []byte(`{"card_uuid":"project=TEAM"}`),
				},
				{
					ID:         "p",
					Component:  "src.prometheus",
					Connection: "proxy",
					Properties: []byte(`{"query":"up"}`),
				},
				sink("m", "j", "p"),
			}},
		})
		done <- err
	}()

	requests := make(map[connection.Kind]collector.SourceRequest)
	for i := range len(entries) - 1 {
		select {
		case got := <-received:
			requests[got.Connection.Kind] = got
		case early := <-done:
			t.Fatalf("run returned before all fetches: %v", early)
		case <-ctx.Done():
			t.Fatal("source did not start")
		}

		if i == 0 {
			for j := range entries {
				entries[j].Revision += 100
			}
		}
	}

	require.NoError(t, <-done)
	require.EqualValues(t, 1, requests[connection.Metabase].Connection.Revision)
	require.EqualValues(t, 2, requests[connection.Jira].Connection.Revision)
	require.EqualValues(
		t,
		3,
		requests[connection.Prometheus].Connection.Revision,
	)
	require.EqualValues(t, 4, requests[connection.Prometheus].Grafana.Revision)
	require.Equal(t, map[string]string{
		"limit": "5",
		"date":  from.Format(time.RFC3339),
		"end":   to.Format(time.RFC3339),
		"plain": "hello",
	}, requests[connection.Metabase].Params)
}

func TestRunSafeMissingConnectionAndSecret(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.postgres": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				return nil, errors.New("unexpected invocation")
			},
		),
		"src.http": fakeSource(
			func(_ context.Context, req collector.SourceRequest) (*table.Table, error) {
				return nil, fmt.Errorf(
					"%w: %s super-secret",
					collector.ErrSourceSecretUnavailable,
					req.CardUUID,
				)
			},
		),
	})
	_, err := r.Run(
		t.Context(),
		pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			{
				ID:         "a",
				Component:  "src.postgres",
				Connection: "Analytics (prod)",
				Properties: []byte(`{"query":"select private_data"}`),
			},
			sink("a"),
		}}},
	)
	require.ErrorContains(t, err, "Analytics (prod)")
	require.NotContains(t, err.Error(), "private_data")

	source := httpSource("a", "")

	source.Properties = []byte(
		`{"card_uuid":"https://example.test/?key=123","secret":"api_token"}`,
	)
	_, err = r.Run(
		t.Context(),
		pipeline.Snapshot{
			DSL: dsl.Report{Nodes: []dsl.Node{source, sink("a")}},
		},
	)
	require.ErrorContains(t, err, "api_token")
	require.NotContains(t, err.Error(), "https://")
	require.NotContains(t, err.Error(), "super-secret")
}
