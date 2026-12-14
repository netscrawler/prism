package generator

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/processor/duck"

	"github.com/stretchr/testify/require"
)

// failedParamEvaluator возвращает ошибку при вычислении параметров запроса.
type failedParamEvaluator struct {
	// fakeEvaluator предоставляет остальные методы тестового интерфейса.
	fakeEvaluator
}

func TestGenerateRecordsGraphCancelledBeforeDispatch(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	runner, err := pipeline.New(
		pipeline.Config{DuckDB: duck.Config{Threads: 2}, Log: log},
		nil,
	)
	require.NoError(t, err)

	g := New(nil, nil, nil, 1, log, Graph{Runner: runner})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	result, err := g.Generate(ctx, models.Report{
		RunID: 19,
		DSL: []byte(`{"schema_version":2,"name":"r","title":"Test","nodes":[
			{"id":"used","component":"xf.sql","properties":{"sql":"select 1"}},
			{"id":"unused","component":"xf.sql","properties":{"sql":"select 2"}},
			{"id":"sink","component":"snk.report","inputs":["used"],"properties":{}}
		]}`),
	})
	require.ErrorIs(t, err, context.Canceled)
	require.NotNil(t, result.Pipeline)
	require.EqualValues(t, 19, result.Pipeline.RunID)
	require.Len(t, result.Pipeline.Telemetry, 3)
	require.Equal(t, "cancelled", result.Pipeline.Telemetry[0].State)
	require.Equal(t, "pruned", result.Pipeline.Telemetry[1].State)
	require.Equal(t, "cancelled", result.Pipeline.Telemetry[2].State)
	require.Nil(t, result.Pipeline.Telemetry[0].StartedAt)
}

// EvalStr возвращает ошибку для проверки обработки неверного параметра.
func (failedParamEvaluator) EvalStr(
	context.Context,
	string,
	time.Time,
	time.Time,
) (string, error) {
	return "", errors.New("bad parameter")
}

// TestGenerate_DoesNotLogSourceSecret проверяет, что ошибка параметра не раскрывает секрет источника в журнале.
func TestGenerate_DoesNotLogSourceSecret(t *testing.T) {
	var logs strings.Builder

	g := &Generator{
		clct: fakeCollector{},
		eval: failedParamEvaluator{},
		log: slog.New(
			slog.NewTextHandler(
				&logs,
				&slog.HandlerOptions{Level: slog.LevelDebug},
			),
		),
	}
	report := models.Report{
		Name: "daily",
		Queries: []models.Card{{
			Title: "orders", Secret: "source-secret-value",
			RawParams: []byte(`{"filter":"=bad"}`),
		}},
	}

	_, _, _, err := g.generate(t.Context(), report)
	if err != nil {
		t.Fatalf("generate() changed parameter-error behavior: %v", err)
	}

	if strings.Contains(logs.String(), "source-secret-value") {
		t.Fatalf("source secret leaked to logs: %s", logs.String())
	}

	if !strings.Contains(logs.String(), "daily") ||
		!strings.Contains(logs.String(), "orders") {
		t.Fatalf("report and query names missing from logs: %s", logs.String())
	}
}

// fakeCollector возвращает подготовленные данные или ошибку сбора.
type fakeCollector struct {
	// data задаёт данные, возвращаемые тестовым сборщиком.
	data models.Dataset
	// err задаёт ошибку, возвращаемую тестовым компонентом.
	err error
}

// Collect возвращает заданные данные и ошибку тестового сборщика.
func (f fakeCollector) Collect(
	_ context.Context,
	_ ...models.Card,
) (models.Dataset, error) {
	return f.data, f.err
}

// fakeEvaluator возвращает заданный результат оценки отчёта.
type fakeEvaluator struct {
	// approve указывает, разрешена ли отправка по условию отчёта.
	approve bool
	// err задаёт ошибку, возвращаемую тестовым компонентом.
	err error
}

// Evaluate возвращает заданное решение и ошибку проверки условия.
func (f fakeEvaluator) Evaluate(
	_ context.Context,
	_ models.Dataset,
	_ string,
) (bool, error) {
	return f.approve, f.err
}

// EvalStr возвращает выражение без вычисления.
func (f fakeEvaluator) EvalStr(
	_ context.Context,
	expr string,
	_, _ time.Time,
) (string, error) {
	return expr, nil
}

// TestGenerate_ExportsOnApprove проверяет generate() напрямую: при
// положительном результате оценки условия (evaluate) собранные данные
// экспортируются в указанный формат.
func TestGenerate_ExportsOnApprove(t *testing.T) {
	g := &Generator{
		clct: fakeCollector{data: models.Dataset{"q1": {{"col": "val"}}}},
		eval: fakeEvaluator{approve: true},
		log:  slog.New(slog.DiscardHandler),
	}

	report := models.Report{
		Name:       "r1",
		Evaluation: "true",
		Exports: []models.Export{
			{Format: models.ReportFormatCsv, FileName: new("out")},
		},
	}

	data, res, approve, err := g.generate(context.Background(), report)
	if err != nil {
		t.Fatalf("generate() error = %v", err)
	}

	if !approve {
		t.Fatalf("generate() approve = false, want true")
	}

	if len(res) != 1 || res[0].FileName != "out_q1.csv" {
		t.Fatalf("generate() res = %+v, want one file named out_q1.csv", res)
	}

	if len(data) != 1 {
		t.Fatalf("generate() data = %+v, want the collected dataset back", data)
	}
}

// TestGenerate_NegativeEvaluationSkipsExport проверяет, что при
// отрицательном результате оценки условия экспорт не выполняется и
// возвращается approve = false, res = nil.
func TestGenerate_NegativeEvaluationSkipsExport(t *testing.T) {
	g := &Generator{
		clct: fakeCollector{data: models.Dataset{}},
		eval: fakeEvaluator{approve: false},
		log:  slog.New(slog.DiscardHandler),
	}

	report := models.Report{Name: "r1", Evaluation: "false"}

	_, res, approve, err := g.generate(context.Background(), report)
	if err != nil {
		t.Fatalf("generate() error = %v", err)
	}

	if approve {
		t.Fatalf("generate() approve = true, want false")
	}

	if res != nil {
		t.Fatalf("generate() res = %+v, want nil", res)
	}
}

func TestGeneratorRejectsInvalidDSL(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	g := New(nil, nil, nil, 1, slog.New(slog.DiscardHandler), Graph{})
	g.Start(ctx)

	_, err := g.Generate(
		ctx,
		models.Report{DSL: []byte(`{"schema_version":1}`)},
	)
	if issue, ok := errors.AsType[dsl.FieldError](
		err,
	); !ok ||
		issue.Code != "invalid_schema_version" {
		t.Fatalf("Generate() error = %v, want invalid_schema_version", err)
	}
}

func TestGenerator_Generate_ReturnsExportedFiles(t *testing.T) {
	g := &Generator{
		c:          make(chan job),
		clct:       fakeCollector{data: models.Dataset{"q1": {{"col": "val"}}}},
		eval:       fakeEvaluator{approve: true},
		numWorkers: 1,
		log:        slog.New(slog.DiscardHandler),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	g.Start(ctx)

	report := models.Report{
		Name:       "r1",
		Evaluation: "true",
		Exports: []models.Export{
			{Format: models.ReportFormatCsv, FileName: new("out")},
		},
	}

	result, err := g.Generate(ctx, report)
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}

	if !result.Approved {
		t.Fatalf("Generate() approve = false, want true")
	}

	if data := result.Files; len(data) != 1 ||
		data[0].FileName != "out_q1.csv" {
		t.Fatalf("Generate() data = %+v", data)
	}
}

// TestGenerator_Generate_NegativeEvaluationReturnsApproveFalse проверяет,
// что через воркер-пул при отрицательной оценке условия Generate
// возвращает approve = false и data = nil без ошибки.
func TestGenerator_Generate_NegativeEvaluationReturnsApproveFalse(
	t *testing.T,
) {
	g := &Generator{
		c:          make(chan job),
		clct:       fakeCollector{data: models.Dataset{}},
		eval:       fakeEvaluator{approve: false},
		numWorkers: 1,
		log:        slog.New(slog.DiscardHandler),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	g.Start(ctx)

	result, err := g.Generate(
		ctx,
		models.Report{Name: "r1", Evaluation: "false"},
	)
	if err != nil {
		t.Fatalf("Generate() error = %v, want nil", err)
	}

	if result.Approved {
		t.Fatalf("Generate() approve = true, want false")
	}

	if data := result.Files; data != nil {
		t.Fatalf("Generate() data = %+v, want nil", data)
	}
}

// TestGenerator_Generate_SharesWorkerPoolAcrossCallers проверяет, что
// несколько одновременных вызовов Generate корректно обслуживаются общим
// пулом воркеров и каждый вызывающий получает свой результат.
func TestGenerator_Generate_SharesWorkerPoolAcrossCallers(t *testing.T) {
	g := &Generator{
		c:          make(chan job),
		clct:       fakeCollector{data: models.Dataset{"q1": {{"col": "val"}}}},
		eval:       fakeEvaluator{approve: true},
		numWorkers: 1,
		log:        slog.New(slog.DiscardHandler),
	}

	ctx := t.Context()

	g.Start(ctx)

	report := models.Report{
		Name:       "r1",
		Evaluation: "true",
		Exports: []models.Export{
			{Format: models.ReportFormatCsv, FileName: new("out")},
		},
	}

	// outcome передаёт результат одного параллельного вызова генератора.
	type outcome struct {
		// data содержит экспортированные данные отчёта.
		data []models.Data
		// err содержит ошибку генерации отчёта.
		err error
	}

	results := make(chan outcome, 2)

	for range 2 {
		go func() {
			result, err := g.Generate(context.Background(), report)
			results <- outcome{data: result.Files, err: err}
		}()
	}

	for range 2 {
		select {
		case o := <-results:
			if o.err != nil {
				t.Errorf("Generate() error = %v", o.err)
			}

			if len(o.data) != 1 || o.data[0].FileName != "out_q1.csv" {
				t.Errorf("Generate() data = %+v", o.data)
			}

		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for Generate result")
		}
	}
}

// TestGenerate_ExportErrors проверяет обработку ошибок экспорта: упали все —
// ошибка с обеими причинами, упал один — остальные доставляются, нет
// экспортов — не ошибка.
func TestGenerate_ExportErrors(t *testing.T) {
	bad1 := models.Export{Format: "bad1"}
	bad2 := models.Export{Format: "bad2"}
	good := models.Export{Format: models.ReportFormatCsv, FileName: new("out")}

	tests := []struct {
		// name задаёт название тестового сценария.
		name string
		// exports задаёт форматы экспорта тестового отчёта.
		exports []models.Export
		// wantRes задаёт ожидаемые результаты экспорта.
		wantRes int
		// wantErrs задаёт ожидаемые ошибки экспорта.
		wantErrs []string
	}{
		{
			"all fail",
			[]models.Export{bad1, bad2},
			0,
			[]string{"all exports failed", "bad1", "bad2"},
		},
		{"one fails", []models.Export{bad1, good}, 1, nil},
		{"no exports", nil, 0, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := &Generator{
				clct: fakeCollector{
					data: models.Dataset{"q1": {{"col": "val"}}},
				},
				eval: fakeEvaluator{approve: true},
				log:  slog.New(slog.DiscardHandler),
			}

			_, res, approve, err := g.generate(
				context.Background(),
				models.Report{
					Name:       "r1",
					Evaluation: "true",
					Exports:    tt.exports,
				},
			)

			if !approve {
				t.Fatalf("approve = false, want true")
			}

			if len(res) != tt.wantRes {
				t.Fatalf("len(res) = %d, want %d", len(res), tt.wantRes)
			}

			if len(tt.wantErrs) == 0 && err != nil {
				t.Fatalf("err = %v, want nil", err)
			}

			for _, w := range tt.wantErrs {
				if err == nil || !strings.Contains(err.Error(), w) {
					t.Fatalf("err = %v, want it to contain %q", err, w)
				}
			}
		})
	}
}

// TestGenerate_IgnoreEvaluateExportsOnNegative проверяет пробный запуск:
// при ложном условии и IgnoreEvaluate экспорт выполняется, approve остаётся false.
func TestGenerate_IgnoreEvaluateExportsOnNegative(t *testing.T) {
	g := &Generator{
		clct: fakeCollector{data: models.Dataset{"q1": {{"col": "val"}}}},
		eval: fakeEvaluator{approve: false},
		log:  slog.New(slog.DiscardHandler),
	}

	report := models.Report{
		Name:           "r1",
		Evaluation:     "false",
		IgnoreEvaluate: true,
		Exports: []models.Export{
			{Format: models.ReportFormatCsv, FileName: new("out")},
		},
	}

	_, res, approve, err := g.generate(context.Background(), report)
	if err != nil {
		t.Fatalf("generate() error = %v", err)
	}

	if approve {
		t.Fatalf("generate() approve = true, want false")
	}

	if len(res) != 1 {
		t.Fatalf("generate() res = %+v, want one exported file", res)
	}
}

// rangeEvaluator запоминает границы периода, переданные в выражение.
type rangeEvaluator struct {
	// fakeEvaluator предоставляет метод проверки условия отчёта.
	fakeEvaluator

	// from задаёт начало ожидаемого периода.
	from *time.Time
	// to задаёт конец ожидаемого периода.
	to *time.Time
}

// EvalStr запоминает границы периода и возвращает исходное выражение.
func (r rangeEvaluator) EvalStr(
	_ context.Context,
	expr string,
	from, to time.Time,
) (string, error) {
	*r.from, *r.to = from, to

	return expr, nil
}

// Period запуска важнее DefaultPeriod отчёта; без обоих — DefaultPeriod.
func TestGenerate_PeriodSelection(t *testing.T) {
	cases := []struct {
		// name задаёт название тестового сценария.
		name string
		// period задаёт период тестового отчёта.
		period models.PeriodName
		// def задаёт период по умолчанию.
		def models.PeriodName
		// wantDuration задаёт ожидаемую длительность периода.
		wantDuration time.Duration
	}{
		{"default yesterday", "", models.PeriodYesterday, 24 * time.Hour},
		{
			"run period overrides",
			models.PeriodWeek,
			models.PeriodYesterday,
			7 * 24 * time.Hour,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var from, to time.Time

			g := &Generator{
				clct: fakeCollector{
					data: models.Dataset{"q1": {{"col": "val"}}},
				},
				eval: rangeEvaluator{from: &from, to: &to},
				log:  slog.New(slog.DiscardHandler),
			}

			report := models.Report{
				Name:          "r1",
				Period:        c.period,
				DefaultPeriod: c.def,
				Queries: []models.Card{
					{Title: "q1", RawParams: []byte(`{"a":"period_from"}`)},
				},
			}

			if _, _, _, err := g.generate(
				context.Background(),
				report,
			); err != nil {
				t.Fatalf("generate() error = %v", err)
			}

			// Сутки в локали могут быть 23/25 ч при смене времени; сверяем по дням.
			if days := to.Sub(from).
				Round(24 * time.Hour); days != c.wantDuration {
				t.Errorf(
					"range = %v..%v, want %v long",
					from,
					to,
					c.wantDuration,
				)
			}
		})
	}
}
