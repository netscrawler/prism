package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/dsl"
	"support_bot/internal/export/table"
	"support_bot/internal/pipeline"
	"support_bot/internal/pkg/secret"

	"github.com/stretchr/testify/require"
)

func checkRunner(t *testing.T) *pipeline.Runner {
	t.Helper()

	return runner(
		t,
		pipeline.Config{Workdir: t.TempDir()},
		map[string]collector.SourceFetcher{
			"src.http": fakeSource(
				func(context.Context, collector.SourceRequest) (*table.Table, error) {
					return numbered(7), nil
				},
			),
		},
	)
}

func TestRunLuaMultipleTables(t *testing.T) {
	t.Parallel()

	xf := dsl.Node{
		ID:        "lua",
		Component: "xf.lua",
		Inputs:    []string{"src"},
		Properties: []byte(
			`{"script_name":"split","outputs":[{"name":"top","columns":[{"name":"value","type":"integer"}]},{"name":"rest"}]}`,
		),
	}
	snap := pipeline.Snapshot{
		Scripts: map[string]string{
			"split": `return {top = inputs.orders, rest = {{value = inputs.orders.records[1].value + 1}}}`,
		},
		DSL: dsl.Report{Nodes: []dsl.Node{
			httpSource("src", "orders"),
			xf,
			sqlNode(
				"combine",
				"",
				"SELECT top.value + rest.value AS total FROM top CROSS JOIN rest",
				"lua",
			),
			sink("combine"),
		}},
	}
	result, err := checkRunner(t).Run(t.Context(), snap)
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{int64(15)}},
		result.Nodes["combine"].Tables["combine"].Rows,
	)
}

func TestRunLuaFailedNodes(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, props, nodeID, code string }{
		{"script", `{"script":"error('private script message')"}`, "lua", "lua_failed"},
		{"missing script", `{"script_name":"missing"}`, "lua", "lua_failed"},
		{"extra output", `{"script":"return {top = inputs.orders, debug = inputs.orders}","outputs":[{"name":"top"}]}`, "lua", "lua_outputs_mismatch"},
		{"column type", `{"script":"return {top = {{value = 'a'}}}","outputs":[{"name":"top","columns":[{"name":"value","type":"number"}]}]}`, "lua", "lua_outputs_mismatch"},
		{"conflict", `{"script":"return {orders = inputs.orders}"}`, "sink", "table_name_conflict"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			nodes := []dsl.Node{
				httpSource("src", "orders"),
				{
					ID:         "lua",
					Component:  "xf.lua",
					Inputs:     []string{"src"},
					Properties: []byte(tc.props),
				},
				sink("src", "lua"),
			}
			result, err := checkRunner(
				t,
			).Run(t.Context(), pipeline.Snapshot{DSL: dsl.Report{Nodes: nodes}})

			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, tc.nodeID, failure.NodeID)
			require.Equal(t, tc.code, failure.Code)
			require.Equal(t, pipeline.Failed, result.Nodes[tc.nodeID].Status)
			require.NotContains(t, err.Error(), "private script message")

			if tc.nodeID == "sink" {
				require.Contains(t, failure.Message, `"src"`)
				require.Contains(t, failure.Message, `"lua"`)
			}
		})
	}
}

func TestRunAssertions(t *testing.T) {
	t.Parallel()

	const refused = "SELECT value < 0 AS ok, 'нет строк' AS message FROM orders"

	for _, tc := range []struct {
		name, sql, mode, code string
		status                pipeline.Status
	}{
		{"pass", "SELECT value > 0 AS ok FROM orders", "", "", pipeline.Succeeded},
		{"fail by default", refused, "", "assertion_failed", pipeline.Failed},
		{"warn", refused, "warn", "", pipeline.Warned},
		{"two rows", "SELECT true AS ok UNION ALL SELECT false", "warn", "sql_failed", pipeline.Failed},
		{"null", "SELECT NULL::BOOLEAN AS ok", "warn", "sql_failed", pipeline.Failed},
		{"wrong type", "SELECT 1 AS ok", "", "sql_failed", pipeline.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			props, err := json.Marshal(
				map[string]string{"sql": tc.sql, "on_fail": tc.mode},
			)
			require.NoError(t, err)

			nodes := []dsl.Node{
				httpSource("src", "orders"),
				{
					ID:         "check",
					Component:  "qa.assert",
					Inputs:     []string{"src"},
					Properties: props,
				},
				sink("check", "src"),
			}
			result, err := checkRunner(
				t,
			).Run(t.Context(), pipeline.Snapshot{DSL: dsl.Report{Nodes: nodes}})
			state := result.Nodes["check"]
			require.Equal(t, tc.status, state.Status)
			require.Empty(t, state.Tables)

			check := result.Telemetry[1]
			require.Equal(t, string(tc.status), check.State)
			require.Equal(t, "qa.assert", check.Component)
			require.NotNil(t, check.StartedAt)
			require.NotContains(t, check.Message, "нет строк")

			if tc.code == "" {
				require.NoError(t, err)
				require.Equal(
					t,
					pipeline.Succeeded,
					result.Nodes["sink"].Status,
				)

				if tc.status == pipeline.Warned {
					require.Equal(t, "нет строк", state.Warning)
					require.Equal(t, "assertion_failed", check.Code)
				}

				return
			}

			var failure *pipeline.NodeError

			require.ErrorAs(t, err, &failure)
			require.Equal(t, "check", failure.NodeID)
			require.Equal(t, tc.code, failure.Code)
			require.Equal(t, pipeline.Pending, result.Nodes["sink"].Status)
			require.Equal(t, "cancelled", result.Telemetry[2].State)
			require.Nil(t, result.Telemetry[2].StartedAt)
			require.Equal(t, tc.code, check.Code)

			if tc.code == "assertion_failed" {
				require.Equal(t, "нет строк", failure.Message)
			}
		})
	}
}

func TestNodeErrorDoesNotLogSQL(t *testing.T) {
	t.Parallel()

	const private = "password_with_report_data"

	secret.Register(secret.String(private))

	nodes := []dsl.Node{
		httpSource("src", ""),
		sqlNode("sql", "", "not valid SQL "+private, "src"),
		sink("sql"),
	}
	result, err := checkRunner(
		t,
	).Run(t.Context(), pipeline.Snapshot{DSL: dsl.Report{Nodes: nodes}})

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "sql_failed", failure.Code)
	require.NotContains(t, err.Error(), private)

	nodesJSON, err := json.Marshal(result.Telemetry)
	require.NoError(t, err)
	require.NotContains(t, string(nodesJSON), private)
	require.NotContains(t, string(nodesJSON), "not valid SQL")

	var logs bytes.Buffer

	slog.New(slog.NewJSONHandler(&logs, nil)).
		Error("node execution", slog.Any("error", failure))
	require.NotContains(t, logs.String(), private)
	require.NotContains(t, logs.String(), "not valid SQL")
	require.Contains(t, logs.String(), `"node_id":"sql"`)
}

func TestRunNodeTimeout(t *testing.T) {
	t.Parallel()

	workdir := t.TempDir()
	r := runner(
		t,
		pipeline.Config{Workdir: workdir, WorkspaceMaxBytes: 1 << 20},
		nil,
	)
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	t.Cleanup(cancel)

	deadline, _ := ctx.Deadline()

	nodes := []dsl.Node{
		{
			ID:         "lua",
			Component:  "xf.lua",
			Properties: []byte(`{"script":"while true do end"}`),
		},
		sink("lua"),
	}
	result, err := r.Run(ctx, pipeline.Snapshot{DSL: dsl.Report{Nodes: nodes}})

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Less(t, time.Since(deadline), time.Second)
	require.Equal(t, "timeout", failure.Code)
	require.Equal(t, "lua", failure.NodeID)
	require.Equal(t, "cancelled", result.Telemetry[0].State)
	require.Equal(t, "timeout", result.Telemetry[0].Code)
	require.NotNil(t, result.Telemetry[0].StartedAt)

	files, err := os.ReadDir(workdir)
	require.NoError(t, err)
	require.Empty(t, files)
}
