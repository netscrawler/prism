package generator

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"support_bot/internal/connection"
	"support_bot/internal/dsl"
	"support_bot/internal/export/format"
	"support_bot/internal/models"
	"support_bot/internal/params"
	"support_bot/internal/pipeline"
)

// Graph связывает исполнитель v2 с источниками подключений и Lua-скриптов.
type Graph struct {
	Runner      *pipeline.Runner
	Connections connection.Provider
	Scripts     pipeline.ScriptLoader
}

// Preview исполняет целевой узел из подготовленного снимка.
func (g *Generator) Preview(
	ctx context.Context, snapshot pipeline.Snapshot, nodeID string,
) (pipeline.PreviewResult, error) {
	if g.graph.Runner == nil {
		return pipeline.PreviewResult{}, errors.New(
			"report graph runner is unavailable",
		)
	}

	return g.graph.Runner.Preview(ctx, snapshot, nodeID)
}

func (g Graph) run(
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
		if err := g.prepareLegacy(ctx, report, &snapshot); err != nil {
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
		result.Files = append(result.Files, file)
	}

	return result, nil
}

func (g Graph) prepareLegacy(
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
