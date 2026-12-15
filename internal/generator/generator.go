// Package generator создаёт содержимое отчётов из собранных данных.
package generator

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"support_bot/internal/models"
	"support_bot/internal/pipeline"
)

// Лимиты ниже ограничивают работу одного задания генерации.
const (
	// generationTimeout освобождает воркер, если сбор, обработка или экспорт
	// отчёта не завершились за отведённое время.
	generationTimeout = 5 * time.Minute
)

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
	Files    []models.Data
	Approved bool
	Pipeline *pipeline.Result
}

// DataHash возвращает хеш итоговых таблиц для дедупликации.
func (r Result) DataHash() string {
	if r.Pipeline != nil {
		return pipeline.HashFinal(r.Pipeline.FinalTables)
	}

	return ""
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

	// graph исполняет отчёты DSL v2.
	graph Graph

	// numWorkers ограничивает число параллельных генераций.
	numWorkers uint8

	// log записывает события и ошибки доставки.
	log *slog.Logger
}

// New создаёт генератор с ограниченным числом воркеров.
func New(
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
		log:        l,
		numWorkers: workers,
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
// обработки, возвращая итоговые таблицы, экспортированные файлы и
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
		if g.graph.Runner != nil {
			planned, err := g.graph.run(ctx, report, nil)
			if planned.Pipeline != nil {
				return planned, err
			}
		}

		return Result{}, ctx.Err()
	}

	r := <-result

	return r.result, r.err
}

// Execute исполняет отчёт в уже выделенном слоте долговечной очереди.
func (g *Generator) Execute(
	ctx context.Context,
	report models.Report,
	snapshot *pipeline.Snapshot,
) (Result, error) {
	return g.graph.run(ctx, report, snapshot)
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
			result, err := g.graph.run(rCtx, j.report, nil)

			cancel()

			j.result <- jobResult{result: result, err: err}
		}
	}
}
