package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/delivery"
	"support_bot/internal/delivery/guard"
	"support_bot/internal/delivery/telegram"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
	"support_bot/internal/generator"
	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/processor/duck"
	"support_bot/internal/runqueue"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegoapi"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
)

var sourceTable = table.Table{
	Columns: []table.Column{{Name: "col", Type: table.String}},
	Rows:    [][]any{{"val"}},
}

type graphSource func(context.Context, collector.SourceRequest) (*table.Table, error)

func (f graphSource) FetchSource(
	ctx context.Context,
	req collector.SourceRequest,
) (*table.Table, error) {
	return f(ctx, req)
}

func newTestGenerator(
	t *testing.T,
	source collector.SourceFetcher,
) *generator.Generator {
	t.Helper()

	if source == nil {
		source = graphSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) {
				return &sourceTable, nil
			},
		)
	}

	log := slog.New(slog.DiscardHandler)
	runner, err := pipeline.New(
		pipeline.Config{
			Workdir: t.TempDir(),
			DuckDB:  duck.Config{Threads: 1},
			Log:     log,
		},
		map[string]collector.SourceFetcher{"src.http": source},
	)
	require.NoError(t, err)

	g := generator.New(1, log, generator.Graph{Runner: runner})
	g.Start(t.Context())

	return g
}

func reportFixture(
	evaluation string,
	format layout.Format,
	rcpts ...models.Recipient,
) models.Report {
	return models.Report{
		Name: "r1",
		DSL: fmt.Appendf(nil, `{
            "schema_version":2,"name":"r1","title":"Test","evaluation":%q,"nodes":[
                {"id":"q1","component":"src.http","properties":{"card_uuid":"https://example.test/","params":{"span":"=period_to - period_from"}}},
                {"id":"export","component":"snk.report","inputs":["q1"],"properties":{
                    "file_name":"out","formats":[%q],"layout":{
                        "page":{"orientation":"portrait"},
                        "rows":[{"blocks":[{"id":"listing","type":"table","w":12,"table":"q1"}]}]
                    }
                }}
            ]
        }`, evaluation, format),
		Recipients: rcpts,
	}
}

// TestOrchestrator_Generate_ReturnsFirstExport проверяет, что при
// положительной оценке условия [Orchestrator.Generate] возвращает
// первый экспортированный файл.
func TestOrchestrator_Generate_ReturnsFirstExport(t *testing.T) {
	o := &Orchestrator{
		gen:  newTestGenerator(t, nil),
		runs: new(fakeRecorder),
		log:  slog.New(slog.DiscardHandler),
	}

	report := goodReport()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	duration, ok := metrics.ReportGenerationDuration.WithLabelValues("web").(prometheus.Metric)
	require.True(t, ok)

	before := new(dto.Metric)
	require.NoError(t, duration.Write(before))

	data, err := o.Generate(ctx, report)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if data.FileName != "out_q1.csv" {
		t.Fatalf("Generate() = %+v, want FileName out_q1.csv", data)
	}

	after := new(dto.Metric)
	require.NoError(t, duration.Write(after))
	require.Equal(
		t,
		before.GetHistogram().GetSampleCount()+1,
		after.GetHistogram().GetSampleCount(),
	)
}

// TestOrchestrator_Generate_NegativeEvaluationIsNotFound проверяет, что при
// отрицательной оценке условия [Orchestrator.Generate] возвращает
// [models.ErrNotFound] (отчёт не подлежит отправке).
func TestOrchestrator_Generate_NegativeEvaluationIsNotFound(t *testing.T) {
	o := &Orchestrator{
		gen:  newTestGenerator(t, nil),
		runs: new(fakeRecorder),
		log:  slog.New(slog.DiscardHandler),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, err := o.Generate(ctx, reportFixture("false", layout.FormatCSV))
	if !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("Generate() error = %v, want models.ErrNotFound", err)
	}
}

type cancellableGraphSource struct{ started chan struct{} }

func (s cancellableGraphSource) FetchSource(
	ctx context.Context,
	_ collector.SourceRequest,
) (*table.Table, error) {
	close(s.started)
	<-ctx.Done()

	return nil, ctx.Err()
}

func TestOrchestrator_Generate_RecordsCancelledGraph(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	source := cancellableGraphSource{started: make(chan struct{})}
	runner, err := pipeline.New(
		pipeline.Config{Workdir: t.TempDir(), DuckDB: duck.Config{Threads: 2}},
		map[string]collector.SourceFetcher{"src.http": source},
	)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)
	gen := generator.New(1, log, generator.Graph{Runner: runner})
	gen.Start(t.Context())

	journal := new(fakeRecorder)
	o := &Orchestrator{gen: gen, log: log, runs: journal}

	report := models.Report{
		RunID: uuid.UUID{41},
		Name:  "r",
		DSL: []byte(`{"schema_version":2,"name":"r","title":"Test","nodes":[
			{"id":"source","component":"src.http","properties":{"card_uuid":"https://example.test/"}},
			{"id":"sink","component":"snk.report","inputs":["source"],"properties":{}}
		]}`),
	}

	done := make(chan error, 1)
	go func() {
		_, run, err := o.generateFile(ctx, report, models.RunKindWeb, nil)
		journal.Finished(context.WithoutCancel(ctx), run)

		done <- err
	}()

	select {
	case <-source.started:
		cancel()
	case err := <-done:
		t.Fatalf("generation finished before source start: %v", err)
	case <-ctx.Done():
		t.Fatal("source did not start")
	}

	require.ErrorIs(t, <-done, context.Canceled)

	run := journal.wait(t)[0]
	require.NoError(t, journal.recordCtxErr)
	require.Equal(t, uuid.UUID{41}, run.ID)
	require.Equal(t, models.RunKindWeb, run.Kind)
	require.Equal(t, models.RunStatusFailed, run.Status)
	require.Len(t, run.Nodes, 2)
	require.Equal(t, "cancelled", run.Nodes[0].State)
	require.NotNil(t, run.Nodes[0].StartedAt)
	require.Equal(t, "cancelled", run.Nodes[1].State)
	require.Nil(t, run.Nodes[1].StartedAt)
}

// fakeLoader подменяет загрузку отчёта по событию в тестах.
type fakeLoader struct {
	// report содержит отчёт, возвращаемый тестовой загрузкой.
	report models.Report
}

// LoadByEvent возвращает тестовый отчёт по событию.
func (f fakeLoader) LoadQueuedRun(
	_ context.Context,
	_ sqlcgen.Run,
) (*models.Report, error) {
	r := f.report

	return &r, nil
}

// fakeRecorder сохраняет записи журнала запусков.
type fakeRecorder struct {
	// mu защищает данные тестовой заглушки.
	mu sync.Mutex
	// runs содержит записанные результаты запусков отчётов.
	runs         []models.Run
	recordCtxErr error

	// prevHash содержит хеш предыдущего успешного запуска.
	prevHash string
	// prevOK указывает, найден ли предыдущий успешный запуск.
	prevOK  bool
	hashErr error
	// hashCalls считает обращения за хешем последнего запуска.
	hashCalls int
}

// LastSuccessHash возвращает тестовый хеш предыдущего успешного запуска.
func (f *fakeRecorder) LastSuccessHash(
	_ context.Context,
	_ string,
) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.hashCalls++

	return f.prevHash, f.prevOK, f.hashErr
}

// Record сохраняет тестовый результат запуска отчёта.
func (f *fakeRecorder) Finished(ctx context.Context, run models.Run) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.runs = append(f.runs, run)
	f.recordCtxErr = ctx.Err()
}

// wait ждёт запись (генерация идёт в горутине) и возвращает копию записей.
func (f *fakeRecorder) wait(t *testing.T) []models.Run {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for {
		f.mu.Lock()

		got := append([]models.Run(nil), f.runs...)
		f.mu.Unlock()

		if len(got) >= 1 {
			return got
		}

		if time.Now().After(deadline) {
			t.Fatalf(
				"timed out waiting for a run record, got %d",
				len(got),
			)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

// fakeSmb падает на пути "bad"; остальные Upload успешны.
type fakeSmb struct{}

// Upload сохраняет тестовый результат доставки отчёта.
func (fakeSmb) Upload(_ context.Context, remote string, _ models.Data) error {
	if remote == "bad" {
		return errors.New("upload failed")
	}

	return nil
}

// fakeTg записывает тексты SendText.
type fakeTg struct {
	// embedded содержит встроенную тестовую реализацию интерфейса.
	delivery.TgSender

	// mu защищает данные тестовой заглушки.
	mu sync.Mutex
	// texts содержит тексты тестовых сообщений.
	texts []string
}

// SendText запоминает текст тестового уведомления.
func (f *fakeTg) SendText(
	_ context.Context,
	_ models.TgChat,
	s string,
) (*models.SentMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.texts = append(f.texts, s)

	return &models.SentMessage{}, nil
}

func (f *fakeTg) SendDocument(
	context.Context,
	models.TgChat,
	[]models.Data,
) ([]models.SentMessage, error) {
	return []models.SentMessage{{MessageID: 1}}, nil
}

// got возвращает сообщения, записанные тестовой заглушкой.
func (f *fakeTg) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return append([]string(nil), f.texts...)
}

// smbRcpt создаёт тестового получателя SMB.
func smbRcpt(remotePath string) models.Recipient {
	return models.Recipient{
		Type:       models.SambaRecipient,
		RemotePath: &remotePath,
	}
}

// goodReport создаёт тестовый отчёт с корректными данными.
func goodReport(rcpts ...models.Recipient) models.Report {
	return reportFixture("true", layout.FormatCSV, rcpts...)
}

func TestGraphWithoutRecipients(t *testing.T) {
	tests := []struct {
		kind       models.RunKind
		format     layout.Format
		wantStatus models.RunStatus
		wantReason string
	}{
		{
			models.RunKindCron,
			layout.FormatCSV,
			models.RunStatusSkipped,
			"no_recipients",
		},
		{models.RunKindCron, layout.FormatHTML, models.RunStatusFailed, ""},
		{models.RunKindManual, layout.FormatCSV, models.RunStatusFailed, ""},
	}

	for _, tt := range tests {
		t.Run(string(tt.kind)+"/"+string(tt.format), func(t *testing.T) {
			o, _ := newRunOrch(t, nil)

			o.snd = nil

			report := reportFixture("true", tt.format)
			run := o.generateAndDeliver(t.Context(), report, tt.kind, nil, nil)
			require.Equal(t, tt.wantStatus, run.Status)
			require.Equal(t, tt.wantReason, run.Reason)
		})
	}
}

// newRunOrch собирает оркестратор с тестовыми зависимостями и журналом запусков.
func newRunOrch(
	t *testing.T,
	sourceErr error,
) (*Orchestrator, *fakeRecorder) {
	t.Helper()

	var source collector.SourceFetcher

	if sourceErr != nil {
		source = graphSource(
			func(context.Context, collector.SourceRequest) (*table.Table, error) { return nil, sourceErr },
		)
	}

	rec := &fakeRecorder{}

	return &Orchestrator{
		gen:  newTestGenerator(t, source),
		snd:  delivery.NewDispatcher(&fakeTg{}, fakeSmb{}, nil, nil),
		runs: rec,
		log:  slog.New(slog.DiscardHandler),
	}, rec
}

// TestOrchestrator_GenerateAndDeliver_RecordsRun проверяет статус записи
// журнала для каждого исхода запуска.
func TestOrchestrator_GenerateAndDeliver_RecordsRun(t *testing.T) {
	badExport := reportFixture("true", layout.FormatPDF, smbRcpt("ok"))

	tests := []struct {
		// name называет тестовый сценарий.
		name      string
		sourceErr error
		// report содержит отчёт, возвращаемый тестовой загрузкой.
		report models.Report
		// wantStatus содержит ожидаемый статус запуска.
		wantStatus models.RunStatus
		// wantReason содержит ожидаемую причину статуса.
		wantReason string
		// wantErr указывает, ожидается ли ошибка.
		wantErr string
	}{
		{
			"success",
			nil,
			goodReport(smbRcpt("ok")),
			models.RunStatusSuccess,
			"",
			"",
		},
		{
			"skipped",
			nil,
			reportFixture("false", layout.FormatCSV, smbRcpt("ok")),
			models.RunStatusSkipped,
			"evaluate",
			"",
		},
		{
			"generate error",
			errors.New("db down"),
			goodReport(smbRcpt("ok")),
			models.RunStatusFailed,
			"",
			"source_failed",
		},
		{
			"all exports failed",
			nil,
			badExport,
			models.RunStatusFailed,
			"",
			"render_failed",
		},
		{
			"no recipients",
			nil,
			goodReport(),
			models.RunStatusFailed,
			"",
			"Не удалось доставить отчёт.",
		},
		{
			"all sends failed",
			nil,
			goodReport(smbRcpt("bad")),
			models.RunStatusFailed,
			"",
			"Не удалось доставить отчёт.",
		},
		{
			"partial",
			nil,
			goodReport(smbRcpt("ok"), smbRcpt("bad")),
			models.RunStatusPartial,
			"",
			"Не удалось доставить отчёт.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, rec := newRunOrch(t, tt.sourceErr)

			chatID := int64(7)
			o.recordGenerated(
				context.Background(),
				tt.report,
				models.RunKindManual,
				&chatID,
			)

			runs := rec.wait(t)
			if len(runs) != 1 {
				t.Fatalf("got %d records, want exactly 1", len(runs))
			}

			r := runs[0]
			if r.Status != tt.wantStatus || r.Reason != tt.wantReason {
				t.Fatalf(
					"status/reason = %s/%q, want %s/%q",
					r.Status,
					r.Reason,
					tt.wantStatus,
					tt.wantReason,
				)
			}

			if tt.wantErr == "" && r.Error != "" ||
				!strings.Contains(r.Error, tt.wantErr) {
				t.Fatalf(
					"error = %q, want it to contain %q",
					r.Error,
					tt.wantErr,
				)
			}

			if r.ReportName != "r1" || r.Kind != models.RunKindManual ||
				r.ChatID != &chatID {
				t.Fatalf("unexpected run fields: %+v", r)
			}

			if r.StartedAt.IsZero() || r.FinishedAt.Before(r.StartedAt) {
				t.Fatalf("bad timestamps: %+v", r)
			}
		})
	}
}

// TestOrchestrator_GenerateAndDeliver_Dedup проверяет подавление повторов боевых запусков.
func TestOrchestrator_GenerateAndDeliver_Dedup(t *testing.T) {
	same := pipeline.HashFinal(map[string]*table.Table{"q1": &sourceTable})

	tests := []struct {
		// name называет тестовый сценарий.
		name string
		// dedup включает подавление повторов в тесте.
		dedup bool
		// kind задаёт вид тестового запуска.
		kind models.RunKind
		// prevHash содержит хеш предыдущего успешного запуска.
		prevHash string
		// prevOK указывает, найден ли предыдущий успешный запуск.
		prevOK bool
		// wantStatus содержит ожидаемый статус запуска.
		wantStatus models.RunStatus
		// wantReason содержит ожидаемую причину статуса.
		wantReason string
		// wantHash содержит ожидаемый хеш данных.
		wantHash string
		// wantCalls задаёт ожидаемое число вызовов.
		wantCalls int
	}{
		{
			"cron same hash", true, models.RunKindCron, same, true,
			models.RunStatusSkipped, "duplicate", same, 1,
		},
		{
			"cron other hash", true, models.RunKindCron, "other", true,
			models.RunStatusSuccess, "", same, 1,
		},
		{
			"cron no previous", true, models.RunKindCron, "", false,
			models.RunStatusSuccess, "", same, 1,
		},
		{
			"manual same hash", true, models.RunKindManual, same, true,
			models.RunStatusSkipped, "duplicate", same, 1,
		},
		{
			"dedup off", false, models.RunKindCron, same, true,
			models.RunStatusSuccess, "", same, 0,
		},
		{
			"telegram no hash", true, models.RunKindTelegram, same, true,
			models.RunStatusSuccess, "", "", 0,
		},
		{
			"test no hash", true, models.RunKindTest, same, true,
			models.RunStatusSuccess, "", "", 0,
		},
		{
			"web no hash", true, models.RunKindWeb, same, true,
			models.RunStatusSuccess, "", "", 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, rec := newRunOrch(t, nil)

			rec.prevHash, rec.prevOK = tt.prevHash, tt.prevOK

			report := goodReport(smbRcpt("ok"))

			report.Dedup = tt.dedup

			o.recordGenerated(context.Background(), report, tt.kind, nil)

			r := rec.wait(t)[0]
			if r.Status != tt.wantStatus || r.Reason != tt.wantReason {
				t.Fatalf("status/reason = %s/%q, want %s/%q",
					r.Status, r.Reason, tt.wantStatus, tt.wantReason)
			}

			if r.DataHash != tt.wantHash {
				t.Fatalf("DataHash = %q, want %q", r.DataHash, tt.wantHash)
			}

			rec.mu.Lock()

			calls := rec.hashCalls
			rec.mu.Unlock()

			if calls != tt.wantCalls {
				t.Fatalf(
					"LastSuccessHash calls = %d, want %d",
					calls,
					tt.wantCalls,
				)
			}
		})
	}
}

func TestQueuedRunDoesNotDeliverWhenDedupComparisonFails(t *testing.T) {
	o, rec := newRunOrch(t, nil)

	rec.hashErr = errors.New("dedup store unavailable")
	o.snd = nil

	report := goodReport(smbRcpt("ok"))

	report.Dedup = true

	run := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindManual,
		nil,
		nil,
	)

	require.Equal(t, models.RunStatusFailed, run.Status)
	require.Equal(t, "dedup_failed", run.ErrorCode)
}

func TestQueuedDashboardWithoutRecipientsDoesNotAdvanceDedup(t *testing.T) {
	o, _ := newRunOrch(t, nil)

	o.snd = nil

	report := reportFixture("true", layout.FormatHTML)

	report.Dedup = true

	run := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindManual,
		nil,
		nil,
	)

	require.Equal(t, models.RunStatusFailed, run.Status)
	require.Empty(t, run.DataHash)
}

func TestOrchestratorQueuedRunPassesKindAndChat(t *testing.T) {
	for _, kind := range []models.RunKind{models.RunKindCron, models.RunKindManual, models.RunKindTest, models.RunKindTelegram} {
		t.Run(string(kind), func(t *testing.T) {
			o, rec := newRunOrch(t, nil)

			o.rL = fakeLoader{report: goodReport(smbRcpt("ok"))}

			snapshot := runqueue.BotSnapshot{}

			if kind == models.RunKindTelegram || kind == models.RunKindTest {
				snapshot.ChatID = new(int64(42))
			}

			raw, err := json.Marshal(snapshot)
			require.NoError(t, err)

			result := o.HandleQueuedRun(t.Context(), sqlcgen.Run{
				Kind: string(kind), Snapshot: raw,
				StartedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
			})
			require.Equal(t, string(models.RunStatusSuccess), result.State)
			result.AfterCommit(t.Context(), time.Now(), result)

			run := rec.wait(t)[0]
			require.Equal(t, kind, run.Kind)
			require.Equal(t, snapshot.ChatID, run.ChatID)
		})
	}
}

type queuedRunTelegramAPI struct{ calls []string }

func (a *queuedRunTelegramAPI) Call(
	_ context.Context,
	url string,
	data *telegoapi.RequestData,
) (*telegoapi.Response, error) {
	a.calls = append(a.calls, path.Base(url))

	if data.BodyStream != nil {
		if _, err := io.Copy(io.Discard, data.BodyStream); err != nil {
			return nil, err
		}
	}

	return &telegoapi.Response{
		Ok: true, Result: []byte(`{"message_id":17,"chat":{"id":42},"date":0}`),
	}, nil
}

func TestQueuedRunStopsTelegramAfterConfirmedDelivery(t *testing.T) {
	o, _ := newRunOrch(t, nil)
	api := &queuedRunTelegramAPI{}
	bot, err := telego.NewBot(
		"1:"+strings.Repeat("a", 35),
		telego.WithAPICaller(api),
	)
	require.NoError(t, err)

	o.snd = delivery.NewDispatcher(
		telegram.NewChatAdaptor(bot, nil, o.log),
		nil,
		nil,
		nil,
	)

	ctx := guard.WithCheck(t.Context(), func(context.Context) error {
		if len(api.calls) > 0 {
			return models.ErrNotFound
		}

		return nil
	})

	report := goodReport()
	result := o.HandleLoadedQueuedRun(ctx, sqlcgen.Run{
		Kind: string(
			models.RunKindTest,
		),
		Snapshot: []byte(`{"telegram_chat_id":42}`),
	}, runqueue.PreparedRun{Report: &report}, nil)

	require.Equal(t, []string{"sendDocument"}, api.calls)
	require.Equal(t, string(models.RunStatusPartial), result.State)
	require.Equal(t, "report_unavailable", result.ErrorCode)
}

func TestQueuedFileRunChecksAccessAfterGeneration(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	o := &Orchestrator{
		gen: newTestGenerator(t, nil), runs: &fakeRecorder{}, log: log,
	}
	ctx := guard.WithCheck(
		t.Context(),
		func(context.Context) error { return models.ErrNotFound },
	)
	report := goodReport()
	result := o.HandleLoadedQueuedRun(
		ctx,
		sqlcgen.Run{Kind: string(models.RunKindWeb)},
		runqueue.PreparedRun{Report: &report, FileOnly: true},
		nil,
	)

	require.Equal(t, string(models.RunStatusCancelled), result.State)
	require.Equal(t, "report_unavailable", result.ErrorCode)
	require.NotEmpty(t, result.Nodes)
}

func (o *Orchestrator) recordGenerated(
	ctx context.Context,
	report models.Report,
	kind models.RunKind,
	chatID *int64,
) {
	run := o.generateAndDeliver(ctx, report, kind, chatID, nil)
	result := o.result(run)
	result.AfterCommit(ctx, time.Now(), result)
}

// TestOrchestrator_GenerateAndDeliver_TestKind проверяет пробный запуск админа:
// доставка при ложном evaluate, служебные строки и их отсутствие для telegram.
func TestOrchestrator_GenerateAndDeliver_TestKind(t *testing.T) {
	chatID := int64(7)

	tests := []struct {
		// name называет тестовый сценарий.
		name      string
		sourceErr error
		// kind задаёт вид тестового запуска.
		kind models.RunKind
		// wantStatus содержит ожидаемый статус запуска.
		wantStatus models.RunStatus
		// wantReason содержит ожидаемую причину статуса.
		wantReason string
		// wantNote задаёт ожидаемую служебную строку; пустое значение означает её отсутствие.
		wantNote string
		// wantEscape задаёт ожидаемое экранирование ошибки.
		wantEscape string
	}{
		{
			"test evaluate false",
			nil,
			models.RunKindTest,
			models.RunStatusSuccess, "", "Условие отчёта пропущено", "",
		},
		{
			"test collector error",
			errors.New("bad <b>"),
			models.RunKindTest,
			models.RunStatusFailed, "", "❌", "source_failed",
		},
		{
			"telegram evaluate false",
			nil,
			models.RunKindTelegram,
			models.RunStatusSkipped, "evaluate", "", "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o, rec := newRunOrch(t, tt.sourceErr)
			tg := &fakeTg{}

			o.snd = delivery.NewDispatcher(tg, fakeSmb{}, nil, nil)

			report := reportFixture("false", layout.FormatCSV, smbRcpt("ok"))

			o.recordGenerated(context.Background(), report, tt.kind, &chatID)

			r := rec.wait(t)[0]
			if r.Kind != tt.kind || r.Status != tt.wantStatus ||
				r.Reason != tt.wantReason {
				t.Fatalf("run = %s/%s/%q", r.Kind, r.Status, r.Reason)
			}

			texts := tg.got()
			if tt.wantNote == "" {
				if len(texts) != 0 {
					t.Fatalf("unexpected notes: %v", texts)
				}

				return
			}

			if len(texts) != 1 || !strings.Contains(texts[0], tt.wantNote) ||
				!strings.Contains(texts[0], tt.wantEscape) {
				t.Fatalf(
					"notes = %q, want %q / %q",
					texts,
					tt.wantNote,
					tt.wantEscape,
				)
			}

			if tt.wantNote == "❌" && !strings.HasPrefix(texts[0], "❌") {
				t.Fatalf("note = %q, want ❌ prefix", texts[0])
			}
		})
	}
}

// Ошибка пробного запуска уходит админу без секретов.
func TestOrchestrator_TestKind_RedactsSecretInError(t *testing.T) {
	secret.Register("orch-secret-777")

	chatID := int64(7)
	o, _ := newRunOrch(
		t,
		errors.New("GET /botorch-secret-777/x: boom"),
	)
	tg := &fakeTg{}

	o.snd = delivery.NewDispatcher(tg, fakeSmb{}, nil, nil)
	o.recordGenerated(
		context.Background(),
		goodReport(smbRcpt("ok")),
		models.RunKindTest,
		&chatID,
	)

	texts := tg.got()
	if len(texts) != 1 || strings.Contains(texts[0], "orch-secret-777") ||
		!strings.Contains(texts[0], "source_failed") {
		t.Fatalf("notes = %q, want masked secret", texts)
	}
}

// Период события берётся только для telegram; cron/manual идут с периодом по умолчанию (today).
func TestOrchestratorQueuedRunPeriod(t *testing.T) {
	cases := []struct {
		// name называет тестовый сценарий.
		name string
		// kind задаёт вид тестового запуска.
		kind models.RunKind
		// period задаёт период тестового отчёта.
		period models.PeriodName
		// want содержит ожидаемое значение.
		want time.Duration
	}{
		{
			"telegram берёт период события",
			models.RunKindTelegram,
			models.PeriodWeek,
			7 * 24 * time.Hour,
		},
		{"cron игнорирует период", models.RunKindCron, "", 24 * time.Hour},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)

			span := make(chan string, 1)
			g := newTestGenerator(
				t,
				graphSource(
					func(_ context.Context, req collector.SourceRequest) (*table.Table, error) {
						span <- req.Params["span"]

						return &sourceTable, nil
					},
				),
			)
			report := goodReport()

			o := &Orchestrator{
				gen:  g,
				rL:   fakeLoader{report: report},
				runs: &fakeRecorder{},
				log:  slog.New(slog.DiscardHandler),
			}

			raw, err := json.Marshal(runqueue.BotSnapshot{Period: c.period})
			require.NoError(t, err)

			_ = o.HandleQueuedRun(
				ctx,
				sqlcgen.Run{Kind: string(c.kind), Snapshot: raw},
			)

			select {
			case value := <-span:
				got, err := time.ParseDuration(value)
				require.NoError(t, err)

				// Сутки в локали могут быть 23/25 ч при смене времени.
				if got.Round(24*time.Hour) != c.want {
					t.Errorf("range length = %v, want about %v", got, c.want)
				}

			case <-time.After(2 * time.Second):
				t.Fatal("источник не получил параметры периода")
			}
		})
	}
}
