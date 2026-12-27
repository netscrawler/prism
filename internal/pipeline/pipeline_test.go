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

	"prism/internal/collector"
	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/export/browser"
	"prism/internal/export/layout"
	"prism/internal/export/table"
	"prism/internal/params"
	"prism/internal/pipeline"
	"prism/internal/processor/duck"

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
	return dsl.Node{
		ID:        "sink",
		Component: "snk.report",
		Inputs:    inputs,
		Properties: []byte(
			`{"title":"Отчёт","formats":["text"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"title","type":"heading","w":12,"text":"Отчёт"}]}]}}`,
		),
	}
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

func TestRunEvaluatesFinalTables(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	otherSink := sink("shared", "upper")

	otherSink.ID = "other_sink"

	nodes := []dsl.Node{
		sink("shared"),
		sqlNode(
			"shared",
			"orders",
			"SELECT value + 1 AS value FROM original",
			"original",
		),
		sqlNode("original", "", "SELECT 4 AS value"),
		sqlNode("upper", "Orders", "SELECT 2 AS value"),
		otherSink,
	}
	snapshot := pipeline.Snapshot{
		DSL: dsl.Report{
			Evaluation: `size(report) != 2 || report.orders[0].value != params.expected || report.Orders[0].value != 2`,
			Nodes:      nodes,
		},
		Params: params.Snapshot{Values: params.Values{"expected": int64(5)}},
	}

	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.True(t, result.Skipped)
	require.Empty(t, result.Artifacts)
	require.Equal(t, pipeline.Skipped, result.Nodes["sink"].Status)
	require.Equal(t, "skipped", result.Telemetry[0].State)
	require.Nil(t, result.Telemetry[0].StartedAt)
	require.Equal(t, pipeline.Skipped, result.Nodes["other_sink"].Status)
	require.Len(t, result.FinalTables, 2)
	require.Same(
		t,
		result.Nodes["shared"].Tables["orders"],
		result.FinalTables["orders"],
	)

	snapshot.IgnoreEvaluate = true
	snapshot.DSL.Evaluation = `this cannot compile`

	result, err = r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.False(t, result.Skipped)
	require.Equal(t, pipeline.Succeeded, result.Nodes["sink"].Status)
	require.Equal(t, "succeeded", result.Telemetry[0].State)
	require.Len(t, result.Artifacts, 2)
}

func TestRunRejectsFinalTableNameConflictBeforeEvaluation(t *testing.T) {
	t.Parallel()

	otherSink := sink("other_producer")

	otherSink.ID = "other_sink"

	r := runner(t, pipeline.Config{}, nil)

	result, err := r.Run(t.Context(), pipeline.Snapshot{DSL: dsl.Report{
		Evaluation: `this cannot compile`,
		Nodes: []dsl.Node{
			sink("producer"),
			sqlNode("producer", "orders", "SELECT 1 AS value"),
			sqlNode("other_producer", "orders", "SELECT 1 AS value"),
			otherSink,
		},
	}})

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "table_name_conflict", failure.Code)
	require.Equal(t, "other_sink", failure.NodeID)
	require.Contains(t, failure.Message, `"producer"`)
	require.Contains(t, failure.Message, `"other_producer"`)
	require.Equal(t, pipeline.Failed, result.Nodes["other_sink"].Status)
}

func TestRunOutputErrorsKeepOtherFormatsAndSinks(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	mixed := sink("orders")

	mixed.Properties = []byte(
		`{"title":"Заказы","formats":["pdf","csv"],"layout":{
		"page":{"orientation":"portrait"},"rows":[
			{"blocks":[{"id":"metric","type":"metric","w":12,"table":"orders","field":"value"}]},
			{"blocks":[{"id":"orders","type":"table","w":12,"table":"orders"}]}
		]}}`,
	)

	other := sink("orders")

	other.ID = "message"
	other.Properties = []byte(
		`{"title":"Сводка","file_name":"сообщение","formats":["text"],"layout":{
		"page":{"orientation":"portrait"},"rows":[
			{"blocks":[{"id":"title","type":"heading","w":12,"text":"${report.title} ${params.label}: ${period_from} — ${period_to}, ${run.time}"}]}
		]}}`,
	)

	snapshot := pipeline.Snapshot{
		DSL: dsl.Report{Name: "Заказы", Nodes: []dsl.Node{
			sqlNode(
				"orders",
				"",
				"SELECT value FROM range(1,3) AS rows(value) ORDER BY value",
			),
			mixed,
			other,
		}},
		Params: params.Snapshot{Values: params.Values{"label": "за день"}},
		Period: pipeline.Period{
			From: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
			To:   time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		},
		RunTime:  time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC),
		Location: time.FixedZone("test", 2*60*60),
	}

	result, err := r.Run(t.Context(), snapshot)
	require.NoError(t, err)
	require.True(t, result.Partial())
	require.Equal(t, "pdf", result.Telemetry[1].FailedFormat)
	require.Empty(t, result.Telemetry[2].FailedFormat)
	require.Equal(t, pipeline.Failed, result.Nodes["sink"].Status)
	require.Equal(t, pipeline.Succeeded, result.Nodes["message"].Status)
	require.Len(t, result.OutputErrors, 1)

	failure := result.OutputErrors[0]
	require.Equal(t, "sink", failure.NodeID)
	require.Equal(t, layout.FormatPDF, failure.Format)
	require.Equal(t, "render_failed", failure.Code)
	require.Equal(t, "/nodes/1/properties/layout/rows/0/blocks/0", failure.Path)
	require.Len(t, result.Artifacts, 2)
	require.Equal(t, "sink", result.Artifacts[0].NodeID)
	require.Equal(t, layout.FormatCSV, result.Artifacts[0].Format)
	require.Equal(t, "Заказы_orders.csv", result.Artifacts[0].Name)
	require.Equal(t, "\uFEFFvalue\n1\n2\n", string(result.Artifacts[0].Bytes))
	require.Equal(t, "message", result.Artifacts[1].NodeID)
	require.Equal(t, "сообщение.txt", result.Artifacts[1].Name)
	require.Equal(
		t,
		"Сводка за день: 14.12.2026 02:00 — 15.12.2026 02:00, 15.12.2026 03:00",
		string(result.Artifacts[1].Bytes),
	)

	snapshot.DSL.Nodes[1].Properties = []byte(
		`{"title":"Заказы","formats":["pdf"],"layout":{
		"page":{"orientation":"portrait"},"rows":[
			{"blocks":[{"id":"metric","type":"metric","w":12,"table":"orders","field":"value"}]}
		]}}`,
	)
	snapshot.DSL.Nodes = snapshot.DSL.Nodes[:2]
	result, err = r.Run(t.Context(), snapshot)
	require.ErrorAs(t, err, &failure)
	require.Equal(t, "render_failed", failure.Code)
	require.False(t, result.Partial())
	require.Empty(t, result.Artifacts)
}

func TestRunFailsWhenSinkProducesNoArtifacts(t *testing.T) {
	t.Parallel()

	r := runner(t, pipeline.Config{}, nil)
	csvSink := sink("orders")

	csvSink.Properties = []byte(
		`{"title":"Отчёт","formats":["csv"],"layout":{"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"title","type":"heading","w":12,"text":"Отчёт"}]}]}}`,
	)

	result, err := r.Run(
		t.Context(),
		pipeline.Snapshot{DSL: dsl.Report{Nodes: []dsl.Node{
			sqlNode("orders", "", "SELECT 1 AS value"), csvSink,
		}}},
	)

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "render_failed", failure.Code)
	require.Equal(t, "/nodes/1/properties/formats", failure.Path)
	require.Equal(t, pipeline.Failed, result.Nodes["sink"].Status)
}

func TestRunSQLBranchesAndOutputNodes(t *testing.T) {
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

	sinkReady := sink("chain", "sql_right")

	sinkReady.ID = "sink_ready"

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
			sinkReady,
		}}},
	)
	require.NoError(t, err)
	require.EqualValues(t, 3, calls.Load())
	require.Equal(t, pipeline.Pruned, result.Nodes["prune"].Status)
	require.Equal(t, "pruned", result.Telemetry[3].State)
	require.Nil(t, result.Telemetry[3].StartedAt)
	require.Equal(t, pipeline.Succeeded, result.Nodes["check"].Status)
	require.Contains(t, result.Nodes["check"].Inputs, "check_source")
	require.Equal(t, pipeline.Succeeded, result.Nodes["lua"].Status)
	require.Equal(t, pipeline.Succeeded, result.Nodes["after_lua"].Status)
	require.Equal(t, pipeline.Succeeded, result.Nodes["sink"].Status)
	require.Equal(t, pipeline.Succeeded, result.Nodes["sink_ready"].Status)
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
			Params: params.Snapshot{
				Values: params.Values{"limit": int64(4)},
			},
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

func TestFunnelWithoutBrowser(t *testing.T) {
	t.Parallel()

	pool, err := browser.NewPool(t.TempDir()+"/missing-chromium", 1)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	funnel := sink("data")

	funnel.Properties = []byte(
		`{"title":"Воронка покупок","formats":["png","html"],"layout":{
		"page":{"orientation":"portrait"},"rows":[{"blocks":[{"id":"funnel","type":"chart","kind":"funnel",
		"w":12,"table":"data","height":"l","title":"Покупатели","label":"stage","value":"users"}]}]}}`,
	)

	result, err := runner(
		t,
		pipeline.Config{Browser: pool},
		nil,
	).Run(t.Context(), pipeline.Snapshot{
		DSL: dsl.Report{Name: "Funnel", Nodes: []dsl.Node{
			sqlNode("data", "", "SELECT 'Визит' AS stage, 10 AS users"), funnel,
		}},
	})
	require.NoError(t, err)
	require.True(t, result.Partial())
	require.Equal(t, "png", result.Telemetry[1].FailedFormat)
	require.Equal(t, "renderer_unavailable", result.Telemetry[1].Code)
	require.Len(t, result.Artifacts, 1)
	require.Equal(t, layout.FormatHTML, result.Artifacts[0].Format)
}
