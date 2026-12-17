package generator

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/processor/duck"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestExecuteUsesDeclaredDefault(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	runner, err := pipeline.New(
		pipeline.Config{DuckDB: duck.Config{Threads: 2}, Log: log},
		nil,
	)
	require.NoError(t, err)

	g := Generator{Runner: runner}

	result, err := g.Execute(t.Context(), models.Report{
		DSL: []byte(`{
			"schema_version": 2, "name": "sales", "title": "Продажи",
			"uses_period": false,
			"evaluation": "params.region == 'msk'",
			"parameters": [
				{"name":"region","type":"string","required":true,"default":"msk"}
			],
			"nodes": [
				{"id":"sales","component":"xf.sql","properties":{"sql":"select region from _params"}},
				{"id":"report","component":"snk.report","inputs":["sales"],"properties":{
					"title":"Продажи","formats":["csv"],"layout":{
						"page":{"orientation":"portrait"},
						"rows":[{"blocks":[{"id":"sales","type":"table","w":12,"table":"sales"}]}]
					}
				}}
			]
		}`),
	}, nil)
	require.NoError(t, err)
	require.True(t, result.Approved)
	require.Equal(
		t,
		[][]any{{"msk"}},
		result.Pipeline.FinalTables["sales"].Rows,
	)
	require.Len(t, result.Files, 1)
}

func TestExecuteRecordsGraphCancelledBeforeStart(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	runner, err := pipeline.New(
		pipeline.Config{DuckDB: duck.Config{Threads: 2}, Log: log},
		nil,
	)
	require.NoError(t, err)

	g := Generator{Runner: runner}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := g.Execute(ctx, models.Report{
		RunID: uuid.UUID{19},
		DSL: []byte(`{"schema_version":2,"name":"r","title":"Test","nodes":[
			{"id":"used","component":"xf.sql","properties":{"sql":"select 1"}},
			{"id":"unused","component":"xf.sql","properties":{"sql":"select 2"}},
			{"id":"sink","component":"snk.report","inputs":["used"],"properties":{}}
		]}`),
	}, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.NotNil(t, result.Pipeline)
	require.Equal(t, uuid.UUID{19}, result.Pipeline.RunID)
	require.Len(t, result.Pipeline.Telemetry, 3)
	require.Equal(t, "cancelled", result.Pipeline.Telemetry[0].State)
	require.Equal(t, "pruned", result.Pipeline.Telemetry[1].State)
	require.Equal(t, "cancelled", result.Pipeline.Telemetry[2].State)
	require.Nil(t, result.Pipeline.Telemetry[0].StartedAt)
}

func TestExecuteRejectsInvalidDSL(t *testing.T) {
	t.Parallel()

	var g Generator

	_, err := g.Execute(
		t.Context(),
		models.Report{DSL: []byte(`{"schema_version":1}`)},
		nil,
	)
	if issue, ok := errors.AsType[dsl.FieldError](
		err,
	); !ok ||
		issue.Code != "invalid_schema_version" {
		t.Fatalf("Execute() error = %v, want invalid_schema_version", err)
	}
}
