// Package generator создаёт содержимое отчётов из собранных данных.
package generator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/exporter"
	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/processor"
)

// Лимиты ниже ограничивают работу одного задания генерации.
const (
	// generationTimeout освобождает воркер, если сбор, обработка или экспорт
	// отчёта не завершились за отведённое время.
	generationTimeout = 5 * time.Minute
)

// Collector задаёт получение наборов данных для карточек отчёта.
type Collector interface {
	// Collect получает наборы данных для карточек отчёта.
	Collect(ctx context.Context, cards ...models.Card) (models.Dataset, error)
}

// Evaluator задаёт вычисление выражений и условия отправки отчёта.
type Evaluator interface {
	// Evaluate проверяет условие отправки на собранных данных.
	Evaluate(
		ctx context.Context,
		data models.Dataset,
		expr string,
	) (bool, error)
	// EvalStr вычисляет строковый параметр для заданного периода.
	EvalStr(
		ctx context.Context,
		expr string,
		from, to time.Time,
	) (string, error)
}

// job передаёт отчёт и контекст в общий пул воркеров [Generator]. Канал
// result возвращает собранные данные, экспорт и решение об отправке.
type job struct {
	// ctx содержит контекст вызова генерации.
	ctx context.Context
	// report содержит отчёт для генерации.
	report models.Report
	// result передаёт результат ожидающему вызову.
	result chan<- jobResult
}

// Result содержит данные, файлы и решение об отправке готового отчёта.
type Result struct {
	Dataset  models.Dataset
	Files    []models.Data
	Approved bool
	Pipeline *pipeline.Result
}

// DataHash возвращает хеш для дедупликации с учётом версии отчёта.
func (r Result) DataHash() string {
	if r.Pipeline != nil {
		return pipeline.HashFinal(r.Pipeline.FinalTables)
	}

	return r.Dataset.Hash()
}

// jobResult хранит результат генерации для ожидающего вызова.
type jobResult struct {
	result Result
	err    error
}

// Generator распределяет генерацию отчётов между ограниченным числом воркеров.
type Generator struct {
	// c передаёт задания воркерам генерации.
	c chan job

	// clct собирает данные из источников отчёта.
	clct Collector

	// eval вычисляет выражения и условие отправки.
	eval Evaluator

	// proc выполняет пайплайн обработки данных.
	proc *processor.Processor
	// graph исполняет отчёты DSL v2.
	graph Graph

	// numWorkers ограничивает число параллельных генераций.
	numWorkers uint8

	// log записывает события и ошибки доставки.
	log *slog.Logger
}

// New создаёт клиент доставки с настройками повторных попыток.
func New(
	clct Collector,
	proc *processor.Processor,
	eval Evaluator,
	workers uint8,
	log *slog.Logger,
	graph Graph,
) *Generator {
	l := log.With(slog.Any("module", "generator"))

	if workers == 0 {
		workers = 1
	}

	return &Generator{
		c:          make(chan job),
		clct:       clct,
		eval:       eval,
		log:        l,
		numWorkers: workers,
		proc:       proc,
		graph:      graph,
	}
}

// Start запускает настроенное число воркеров до отмены контекста.
func (g *Generator) Start(ctx context.Context) {
	for i := range g.numWorkers {
		go g.worker(ctx, g.c, i)
	}
}

// Generate отправляет report в общий пул воркеров и блокируется до его
// обработки, возвращая собранный dataset, экспортированные файлы и
// результат оценки условия отправки. Метод не делает никакой
// специфичной для вызывающего кода интерпретации результата — доставка
// отчета и любая семантика "не найдено" остаются ответственностью
// вызывающего кода.
func (g *Generator) Generate(
	ctx context.Context,
	report models.Report,
) (Result, error) {
	result := make(chan jobResult, 1)

	select {
	case g.c <- job{ctx: ctx, report: report, result: result}:
	case <-ctx.Done():
		if len(report.DSL) > 0 && g.graph.Runner != nil {
			planned, err := g.graph.run(ctx, report)
			if planned.Pipeline != nil {
				return planned, err
			}
		}

		return Result{}, ctx.Err()
	}

	if len(report.DSL) > 0 {
		r := <-result

		return r.result, r.err
	}

	select {
	case r := <-result:
		return r.result, r.err
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// generate разрешает параметры запросов, собирает и обрабатывает данные,
// оценивает условие отправки и экспортирует результат. Доставку выполняет
// вызывающий код после получения результата генерации.
func (g *Generator) generate(
	ctx context.Context,
	report models.Report,
) (data models.Dataset, res []models.Data, approve bool, err error) {
	l := g.log
	l.DebugContext(
		ctx,
		"start generating report",
		slog.String("report", report.Name),
	)

	p := cmp.Or(report.Period, report.DefaultPeriod, models.PeriodToday)

	from, to, err := p.Range(time.Now())
	if err != nil {
		return nil, nil, false, fmt.Errorf("report period: %w", err)
	}

	var queries []models.Card

	for _, q := range report.Queries {
		resolveErr := q.ResolveParams(ctx, g.eval, from, to)
		if resolveErr != nil {
			l.ErrorContext(
				ctx,
				"resolving query params",
				slog.Any("error", resolveErr),
				slog.String("query", q.Title),
			)
		}

		queries = append(queries, q)
	}

	data, err = g.clct.Collect(metrics.WithReport(ctx, report.Name), queries...)
	if err != nil && !errors.Is(err, collector.ErrEmtyCard) {
		l.ErrorContext(ctx, "error while collect data", slog.Any("error", err))

		return nil, nil, false, err
	}

	if report.Pipeline != nil {
		l.InfoContext(
			ctx,
			"start pipeline for report",
			slog.Any("pipeline", report.Pipeline.Name),
			slog.Any("report", report.Name),
		)

		processed, processErr := g.proc.Process(ctx, data, report.Pipeline)
		if processErr != nil {
			l.ErrorContext(
				ctx,
				"pipeline execution error, stop generate report",
				slog.Any("error", processErr),
			)

			return nil, nil, false, processErr
		}

		data = processed
	}

	approve, err = g.eval.Evaluate(ctx, data, report.Evaluation)
	if err != nil {
		l.ErrorContext(
			ctx,
			"error while evaluate report",
			slog.Any("error", err),
		)

		return nil, nil, false, err
	}

	if !approve && !report.IgnoreEvaluate {
		l.InfoContext(ctx, "negative result of evaluating, don`t send report")

		return data, nil, false, nil
	}

	res = make([]models.Data, 0, len(report.Exports))

	var exportErr error

	for _, e := range report.Exports {
		r, err := exporter.Export(data, e)
		if err != nil {
			l.ErrorContext(
				ctx,
				"error while export report",
				slog.Any("error", err),
				slog.Any("export", e),
			)

			exportErr = errors.Join(exportErr, err)

			continue
		}

		res = append(res, r...)
	}

	// Частично упавшие экспорты не ошибка: доставляем то, что получилось.
	if len(res) == 0 && len(report.Exports) > 0 {
		return data, nil, approve, fmt.Errorf(
			"all exports failed: %w",
			exportErr,
		)
	}

	return data, res, approve, nil
}

// worker обрабатывает задания генерации с отдельным ограничением времени для каждого.
func (g *Generator) worker(ctx context.Context, jobs <-chan job, id uint8) {
	g.log.DebugContext(ctx, fmt.Sprintf("start worker %d", id))

	for {
		select {
		case <-ctx.Done():
			g.log.DebugContext(ctx, "context cancelled")

			return

		case j, ok := <-jobs:
			if !ok {
				g.log.DebugContext(ctx, "jobs chan closed")

				return
			}

			rCtx, cancel := context.WithTimeout(j.ctx, generationTimeout)
			result, err := g.runReport(rCtx, j.report)

			cancel()

			j.result <- jobResult{result: result, err: err}
		}
	}
}
