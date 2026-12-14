package postgres

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/connection"
	"support_bot/internal/dsl"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/orchestrator"
	"support_bot/internal/pipeline"
	"support_bot/internal/processor/duck"

	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

const (
	graphReportDSL = `{
	"schema_version":2,"name":"orders","title":"Заказы","active":true,
	"evaluation":"size(report.daily) == 2","recipients":["test"],"nodes":[
		{"id":"orders","component":"src.postgres","connection":"main",
		 "properties":{"query":"select @a as amount","params":{"a":"1"}}},
		{"id":"daily","component":"xf.sql","inputs":["orders"],
		 "properties":{"sql":"SELECT amount::BIGINT AS amount, amount::DECIMAL(18,2) AS total, DATE '2026-12-14' AS day FROM orders ORDER BY amount"}},
		{"id":"meta","output":"_meta","component":"xf.sql","inputs":["orders"],
		 "properties":{"sql":"SELECT 'За день' AS period FROM orders LIMIT 1"}},
		{"id":"export","component":"snk.report","inputs":["daily","meta"],
		 "properties":{"title":"Сводка","formats":["csv"],"layout":{
		  "page":{"orientation":"portrait"},"rows":[{"blocks":[
			{"id":"listing","type":"table","w":12,"table":"daily"}
		  ]}]}}}
	]}`
)

func TestV2ReportThroughOrchestrator(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)

	gen, mock := newReportGenerator(ctx, t)
	report := models.Report{
		Name: "orders",
		DSL:  []byte(graphReportDSL),
		Recipients: []models.Recipient{
			{
				Name:       "test",
				Type:       models.SambaRecipient,
				RemotePath: new("reports"),
			},
		},
	}
	require.True(t, dsl.Validate(report.DSL, dsl.ValidationContext{}).Valid)

	expectReportQuery(mock)

	generated, err := gen.Generate(ctx, report)
	require.NoError(t, err)
	require.Equal(t, []table.Column{
		{Name: "amount", Type: table.Integer},
		{Name: "total", Type: table.Number},
		{Name: "day", Type: table.Date},
	}, generated.Pipeline.FinalTables["daily"].Columns)
	require.NotEmpty(t, generated.DataHash())

	expectReportQuery(mock)

	message, run := executeReport(ctx, t, gen, report, nil)
	require.NotNil(t, message)
	require.Len(t, message.Files, 1)
	require.Equal(t, layout.FormatCSV, message.Files[0].Format)
	require.Equal(t, "orders_daily.csv", message.Files[0].FileName)
	require.Contains(t, message.Files[0].Data.String(), "amount;total;day")
	require.Equal(t, "За день", message.Meta["period"])
	require.Equal(t, models.RunStatusSuccess, run.Status)
	require.Equal(t, run.ID, message.Files[0].RunID)
	require.Len(t, run.Nodes, 4)
	require.Equal(t, "succeeded", run.Nodes[0].State)
	require.Equal(
		t,
		[]models.RunNodeTable{{Name: "orders", Rows: 2}},
		run.Nodes[0].Tables,
	)
	require.Equal(t, []models.RunNodeArtifact{{
		Name: "orders_daily.csv", Size: message.Files[0].Data.Len(),
	}}, run.Nodes[3].Artifacts)
	require.Equal(t, generated.DataHash(), run.DataHash)
	require.NoError(t, mock.ExpectationsWereMet())

	partial := strings.Replace(graphReportDSL, `["csv"]`, `["pdf","csv"]`, 1)

	partial = strings.Replace(
		partial,
		`{"id":"listing"`,
		`{"id":"metric","type":"metric","w":6,"table":"daily","field":"amount"},{"id":"listing"`,
		1,
	)
	partial = strings.Replace(
		partial,
		`"w":12,"table":"daily"`,
		`"w":6,"table":"daily"`,
		1,
	)
	report.DSL = []byte(partial)
	require.True(t, dsl.Validate(report.DSL, dsl.ValidationContext{}).Valid)

	expectReportQuery(mock)

	message, run = executeReport(
		ctx,
		t,
		gen,
		report,
		errors.New("test receiver unavailable"),
	)
	require.NotNil(t, message)
	require.Len(t, message.Files, 1)
	require.Equal(t, models.RunStatusPartial, run.Status)
	require.Contains(t, run.Error, "render_failed")
	require.Contains(t, run.Error, "/nodes/3/properties/layout/rows/0/blocks/0")
	require.Contains(t, run.Error, "test receiver unavailable")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestV2GeneratorReturnsLuaOutputMismatch(t *testing.T) {
	t.Parallel()

	gen, mock := newReportGenerator(t.Context(), t)
	raw := strings.Replace(graphReportDSL,
		`"id":"daily","component":"xf.sql","inputs":["orders"],
		 "properties":{"sql":"SELECT amount::BIGINT AS amount, amount::DECIMAL(18,2) AS total, DATE '2026-12-14' AS day FROM orders ORDER BY amount"}`,
		`"id":"daily","component":"xf.lua","inputs":["orders"],
		 "properties":{"script":"return { debug = inputs.orders }","outputs":[{"name":"daily"}]}`, 1)
	require.True(t, dsl.Validate([]byte(raw), dsl.ValidationContext{}).Valid)

	expectReportQuery(mock)

	_, err := gen.Generate(t.Context(), models.Report{DSL: []byte(raw)})

	var failure *pipeline.NodeError

	require.ErrorAs(t, err, &failure)
	require.Equal(t, "lua_outputs_mismatch", failure.Code)
	require.Equal(t, "daily", failure.NodeID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestV2HTMLIsDownloadableWithoutDelivery(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)

	gen, mock := newReportGenerator(ctx, t)
	raw := strings.NewReplacer(`["csv"]`, `["html"]`, `"recipients":["test"],`, "").
		Replace(graphReportDSL)
	report := models.Report{Name: "orders", DSL: []byte(raw)}
	require.True(t, dsl.Validate(report.DSL, dsl.ValidationContext{}).Valid)

	expectReportQuery(mock)

	journal := graphRunJournal{runs: make(chan models.Run, 1)}
	orch := orchestrator.New(
		nil,
		nil,
		nil,
		nil,
		gen,
		nil,
		nil,
		journal,
		slog.New(slog.DiscardHandler),
	)
	file, err := orch.Generate(ctx, report)
	require.NoError(t, err)
	require.Equal(t, layout.FormatHTML, file.Format)
	require.Equal(t, "orders.html", file.FileName)

	run := <-journal.runs
	require.Equal(t, models.RunKindWeb, run.Kind)
	require.Equal(t, models.RunStatusSuccess, run.Status)
	require.Equal(t, run.ID, file.RunID)
	require.Len(t, run.Nodes, 4)

	expectReportQuery(mock)

	message, run := executeReport(ctx, t, gen, report, nil)
	require.Nil(t, message)
	require.Equal(t, models.RunStatusSuccess, run.Status)
	require.Empty(t, run.DataHash)

	expectReportQuery(mock)

	report.Recipients = []models.Recipient{
		{Type: models.SambaRecipient, RemotePath: new("reports")},
	}
	message, run = executeReport(ctx, t, gen, report, nil)
	require.Nil(t, message)
	require.Equal(t, models.RunStatusSkipped, run.Status)
	require.Equal(t, "nothing_to_deliver", run.Reason)
	require.NoError(t, mock.ExpectationsWereMet())
}

func newReportGenerator(
	ctx context.Context,
	t *testing.T,
) (*generator.Generator, pgxmock.PgxPoolIface) {
	t.Helper()

	source, mock := newMocked(t)
	runner, err := pipeline.New(
		pipeline.Config{Workdir: t.TempDir(), DuckDB: duck.Config{Threads: 2}},
		map[string]collector.SourceFetcher{"src.postgres": source},
	)
	require.NoError(t, err)

	gen := generator.New(
		nil,
		nil,
		nil,
		1,
		slog.New(slog.DiscardHandler),
		generator.Graph{
			Runner: runner,
			Connections: connection.NewStaticProvider([]connection.Entry{
				{
					Kind:   connection.Postgres,
					Name:   "main",
					Config: Config{DSN: "postgres://reader@localhost/main"},
				},
			}),
		},
	)
	gen.Start(ctx)

	return gen, mock
}

func expectReportQuery(mock pgxmock.PgxPoolIface) {
	mock.ExpectBeginTx(pgx.TxOptions{AccessMode: pgx.ReadOnly})
	mock.ExpectExec(`SET LOCAL statement_timeout = 30000`).
		WillReturnResult(pgxmock.NewResult("SET", 0))
	mock.ExpectQuery(`select @a as amount`).WithArgs(pgx.NamedArgs{"a": "1"}).
		WillReturnRows(pgxmock.NewRows([]string{"amount"}).AddRow(int64(2)).AddRow(int64(5)))
	mock.ExpectRollback()
}

type graphReportLoader struct{ report models.Report }

func (l graphReportLoader) LoadByEvent(
	context.Context,
	string,
	bool,
) (*models.Report, error) {
	report := l.report

	return &report, nil
}

type graphReportSender struct {
	message chan *models.Message
	err     error
}

func (s graphReportSender) Send(
	_ context.Context,
	message *models.Message,
) ([]models.SentMessage, int, error) {
	s.message <- message

	if s.err != nil {
		return nil, 0, s.err
	}

	return nil, 1, nil
}

func (graphReportSender) TgText(
	context.Context,
	int64,
	string,
) error {
	return nil
}

type graphRunJournal struct{ runs chan models.Run }

func (graphRunJournal) ReserveID(context.Context) (int64, error) {
	return 42, nil
}

func (j graphRunJournal) Record(
	_ context.Context,
	run models.Run,
) {
	j.runs <- run
}

func (graphRunJournal) LastSuccessHash(
	context.Context,
	string,
) (string, bool) {
	return "", false
}

func executeReport(
	ctx context.Context,
	t *testing.T,
	gen *generator.Generator,
	report models.Report,
	sendErr error,
) (*models.Message, models.Run) {
	t.Helper()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	events := make(chan models.Event, 1)
	sender := graphReportSender{
		message: make(chan *models.Message, 1),
		err:     sendErr,
	}
	journal := graphRunJournal{runs: make(chan models.Run, 1)}
	orch := orchestrator.New(
		events,
		nil,
		nil,
		graphReportLoader{report},
		gen,
		sender,
		nil,
		journal,
		slog.New(slog.DiscardHandler),
	)
	orch.Start(ctx)

	events <- models.Event{Name: report.Name, Type: models.EventTypeGenReport}

	select {
	case run := <-journal.runs:
		select {
		case message := <-sender.message:
			return message, run
		default:
			return nil, run
		}

	case <-ctx.Done():
		t.Fatalf("отчёт не появился в журнале: %v", ctx.Err())

		return nil, models.Run{}
	}
}
