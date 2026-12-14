package pipeline_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/dsl"
	"support_bot/internal/export/table"
	"support_bot/internal/models"
	"support_bot/internal/params"
	"support_bot/internal/pipeline"

	"github.com/stretchr/testify/require"
)

func TestRunSQLFiltersByParameter(t *testing.T) {
	t.Parallel()

	const quoted = "O'Reilly"

	orders := &table.Table{
		Columns: []table.Column{{Name: "region", Type: table.String}},
		Rows:    [][]any{{"msk"}, {quoted}, {"OReilly"}},
	}
	r := runner(t, pipeline.Config{}, map[string]collector.SourceFetcher{
		"src.http": fakeSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				return orders, nil
			},
		),
	})
	check := dsl.Node{
		ID: "check", Component: "qa.assert", Inputs: []string{"orders"},
		Properties: []byte(`{"sql":"SELECT count(*) = 1 AS ok FROM _params"}`),
	}
	filtered := sqlNode("filtered", "", `
		SELECT region FROM orders WHERE region = (SELECT region FROM _params)
	`, "orders")
	report := dsl.Report{
		Parameters: []params.Decl{{Name: "region", Type: params.TypeString}},
		Nodes: []dsl.Node{
			httpSource("orders", ""),
			check,
			filtered,
			sink("check", "filtered"),
		},
	}

	for _, region := range []string{"msk", quoted} {
		t.Run(region, func(t *testing.T) {
			t.Parallel()

			result, err := r.Run(t.Context(), pipeline.Snapshot{
				DSL: report,
				Params: params.Snapshot{
					Values: params.Values{"region": region},
				},
				IgnoreEvaluate: true,
			})
			require.NoError(t, err)
			require.Equal(t, pipeline.Succeeded, result.Nodes["check"].Status)
			require.Equal(
				t,
				[][]any{{region}},
				result.FinalTables["filtered"].Rows,
			)
		})
	}
}

func TestRunSQLParameterColumnTypes(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC)
	stamp := day.Add(9*time.Hour + 5*time.Minute)
	result, err := runner(
		t,
		pipeline.Config{},
		nil,
	).Run(t.Context(), pipeline.Snapshot{
		IgnoreEvaluate: true,
		DSL: dsl.Report{
			Parameters: []params.Decl{
				{Name: "select", Type: params.TypeString},
				{Name: "quantity", Type: params.TypeInteger},
				{Name: "rate", Type: params.TypeNumber},
				{Name: "eligible", Type: params.TypeBoolean},
				{Name: "day", Type: params.TypeDate},
				{Name: "stamp", Type: params.TypeDateTime},
			},
			Nodes: []dsl.Node{
				sqlNode("columns", "", "SELECT * FROM _params"),
				sink("columns"),
			},
		},
		Params: params.Snapshot{Values: params.Values{
			"quantity": int64(
				9223372036854775807,
			),
			"rate":       1.5,
			"eligible":   false,
			"day":        day,
			"stamp":      stamp,
			"undeclared": "ignored",
		}},
	})
	require.NoError(t, err)

	data := result.FinalTables["columns"]
	require.Equal(t, []table.Column{
		{Name: "select", Type: table.String},
		{Name: "quantity", Type: table.Integer},
		{Name: "rate", Type: table.Number},
		{Name: "eligible", Type: table.Boolean},
		{Name: "day", Type: table.Date},
		{Name: "stamp", Type: table.DateTime},
	}, data.Columns)
	require.Equal(
		t,
		[][]any{{nil, int64(9223372036854775807), 1.5, false, day, stamp}},
		data.Rows,
	)
}

func TestRunSQLFiltersByYesterday(t *testing.T) {
	t.Parallel()

	location := time.FixedZone("MSK", 3*60*60)
	now := time.Date(2026, time.December, 15, 13, 30, 0, 0, location)
	from, to, err := models.PeriodYesterday.Range(now)
	require.NoError(t, err)

	filtered := sqlNode("filtered", "", `
		SELECT event FROM (VALUES
			(TIMESTAMPTZ '2026-12-13 20:59:59+00', 'before'),
			(TIMESTAMPTZ '2026-12-13 21:00:00+00', 'start'),
			(TIMESTAMPTZ '2026-12-14 20:59:59+00', 'during'),
			(TIMESTAMPTZ '2026-12-14 21:00:00+00', 'end')
		) AS events(event_time, event), _params
		WHERE event_time >= period_from AND event_time < period_to
		ORDER BY event_time
	`)
	result, err := runner(
		t,
		pipeline.Config{},
		nil,
	).Run(t.Context(), pipeline.Snapshot{
		IgnoreEvaluate: true,
		DSL: dsl.Report{
			UsesPeriod: true,
			Nodes:      []dsl.Node{filtered, sink("filtered")},
		},
		Period: pipeline.Period{From: from, To: to},
	})
	require.NoError(t, err)
	require.Equal(
		t,
		[][]any{{"start"}, {"during"}},
		result.FinalTables["filtered"].Rows,
	)
}

func TestRunSQLRejectsReservedLuaTableName(t *testing.T) {
	t.Parallel()

	xf := dsl.Node{
		ID: "lua", Component: "xf.lua", Inputs: []string{"src"},
		Properties: []byte(`{"script":"return {_PaRaMs = inputs.orders}"}`),
	}
	nodes := []dsl.Node{
		httpSource("src", "orders"),
		xf,
		sqlNode("selected", "", "SELECT value FROM orders", "src", "lua"),
		sink("selected"),
	}
	result, err := checkRunner(t).Run(t.Context(), pipeline.Snapshot{
		DSL: dsl.Report{Nodes: nodes},
	})

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "reserved_table_name", failure.Code)
	require.Equal(t, "selected", failure.NodeID)
	require.Equal(t, pipeline.Failed, result.Nodes["selected"].Status)
}

func TestRunSQLWithoutParameterColumns(t *testing.T) {
	t.Parallel()

	count := sqlNode("tables", "", `
		SELECT count(*) AS total FROM information_schema.tables
		WHERE table_name = '_params'
	`)
	result, err := runner(
		t,
		pipeline.Config{},
		nil,
	).Run(t.Context(), pipeline.Snapshot{
		IgnoreEvaluate: true,
		DSL:            dsl.Report{Nodes: []dsl.Node{count, sink("tables")}},
	})
	require.NoError(t, err)
	require.Equal(t, [][]any{{int64(0)}}, result.FinalTables["tables"].Rows)
}

func TestRunLuaReadsParametersAfterSQL(t *testing.T) {
	t.Parallel()

	from := time.Date(2026, time.December, 14, 0, 0, 0, 0, time.UTC)
	props, err := json.Marshal(map[string]string{"script": `
		assert(params.period_from == '2026-12-14T00:00:00Z')
		assert(params.period_to == '2026-12-15T00:00:00Z')
		return {report = {{region = params.region}}}
	`})
	require.NoError(t, err)

	lua := dsl.Node{
		ID: "lua", Component: "xf.lua", Inputs: []string{"prepared"},
		Properties: props,
	}

	report := dsl.Report{
		UsesPeriod: true,
		Parameters: []params.Decl{{Name: "region", Type: params.TypeString}},
		Nodes: []dsl.Node{
			sqlNode("prepared", "", "SELECT region FROM _params"),
			lua,
			sink("lua"),
		},
	}
	result, err := runner(
		t,
		pipeline.Config{},
		nil,
	).Run(t.Context(), pipeline.Snapshot{
		DSL:    report,
		Params: params.Snapshot{Values: params.Values{"region": "msk"}},
		Period: pipeline.Period{
			From: from,
			To:   from.AddDate(0, 0, 1),
		},
		IgnoreEvaluate: true,
	})
	require.NoError(t, err)
	require.Equal(t, [][]any{{"msk"}}, result.FinalTables["report"].Rows)
}
