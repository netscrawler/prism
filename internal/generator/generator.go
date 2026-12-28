// Package generator исполняет граф отчёта и собирает файлы для выдачи и доставки.
package generator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"prism/internal/connection"
	"prism/internal/dsl"
	"prism/internal/export/format"
	"prism/internal/export/layout"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/pipeline"
)

// Generator исполняет отчёт по готовому снимку или подготавливает его из DSL.
type Generator struct {
	Runner      *pipeline.Runner
	Connections connection.Provider
	Scripts     pipeline.ScriptLoader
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

// Preview исполняет целевой узел из подготовленного снимка.
func (g *Generator) Preview(
	ctx context.Context, snapshot pipeline.Snapshot, nodeID string,
) (pipeline.PreviewResult, error) {
	if g.Runner == nil {
		return pipeline.PreviewResult{}, errors.New(
			"report graph runner is unavailable",
		)
	}

	return g.Runner.Preview(ctx, snapshot, nodeID)
}

// Execute выполняет граф в слоте очереди. Без снимка параметры и зависимости
// разрешаются при запуске, в том числе для публичной выгрузки.
func (g *Generator) Execute(
	ctx context.Context,
	report models.Report,
	pinned *pipeline.Snapshot,
) (Result, error) {
	var snapshot pipeline.Snapshot

	if pinned != nil {
		snapshot = *pinned
	} else {
		definition, err := dsl.Parse(report.DSL)
		if err != nil {
			return Result{}, err
		}

		snapshot.DSL = definition
		snapshot.DatasetActor = report.DatasetActor

		if report.PublicOutputs != nil {
			snapshot.PublicFormats = make(map[string][]layout.Format)
			for _, output := range report.PublicOutputs {
				snapshot.PublicFormats[output.NodeID] = append(
					snapshot.PublicFormats[output.NodeID],
					output.Format,
				)
			}
		}

		snapshot.Location = format.ReportLocation(nil)
		snapshot.RunTime = time.Now().In(snapshot.Location)
	}

	if g.Runner == nil {
		return Result{}, errors.New("report graph runner is unavailable")
	}

	snapshot.RunID = report.RunID
	snapshot.IgnoreEvaluate = report.IgnoreEvaluate

	if ctxErr := ctx.Err(); ctxErr != nil {
		return Result{Pipeline: g.Runner.Unstarted(ctx, snapshot)}, ctxErr
	}

	if pinned == nil {
		if err := g.prepareUnpinned(ctx, report, &snapshot); err != nil {
			return Result{Pipeline: g.Runner.Unstarted(ctx, snapshot)}, err
		}
	}

	graph, err := g.Runner.Run(ctx, snapshot)
	result := Result{Pipeline: graph}

	if err != nil {
		return result, err
	}

	result.Approved = !graph.Skipped
	result.Files = make([]models.Data, 0, len(graph.Artifacts))

	for _, artifact := range graph.Artifacts {
		file := models.NewArtifactData(
			artifact.Format,
			artifact.Name,
			artifact.Bytes,
		)

		file.RunID = artifact.RunID
		file.ArtifactID = artifact.ID

		if artifact.HTML != nil {
			file.ScriptHashes = artifact.HTML.ScriptHashes
		}

		result.Files = append(result.Files, file)
	}

	return result, nil
}

func (g *Generator) prepareUnpinned(
	ctx context.Context,
	report models.Report,
	snapshot *pipeline.Snapshot,
) error {
	resolved, fields := params.Resolve(
		snapshot.DSL.Parameters,
		nil,
		params.SourceDefault,
	)
	if len(fields) > 0 {
		issues := make([]error, len(fields))
		for i, field := range fields {
			issues[i] = field
		}

		return errors.Join(issues...)
	}

	snapshot.Params = resolved

	if snapshot.DSL.UsesPeriod {
		period := cmp.Or(
			report.Period,
			models.PeriodName(snapshot.DSL.DefaultPeriod),
		)

		from, to, periodErr := period.Range(snapshot.RunTime)
		if periodErr != nil {
			return fmt.Errorf("report period: %w", periodErr)
		}

		snapshot.Period = pipeline.Period{From: from, To: to, Preset: period}
	}

	return snapshot.LoadDependencies(ctx, g.Connections, g.Scripts)
}
