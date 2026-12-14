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

func (g Graph) run(ctx context.Context, report models.Report) (Result, error) {
	definition, err := dsl.Parse(report.DSL)
	if err != nil {
		return Result{}, err
	}

	if g.Runner == nil {
		return Result{}, errors.New("report graph runner is unavailable")
	}

	location := format.ReportLocation(nil)
	snapshot := pipeline.Snapshot{
		RunID:          report.RunID,
		DSL:            definition,
		Location:       location,
		RunTime:        time.Now().In(location),
		IgnoreEvaluate: report.IgnoreEvaluate,
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return Result{Pipeline: g.Runner.Unstarted(ctx, snapshot)}, ctxErr
	}

	resolved, fields := params.Resolve(
		definition.Parameters,
		nil,
		params.SourceDefault,
	)
	if len(fields) > 0 {
		issues := make([]error, len(fields))
		for i, field := range fields {
			issues[i] = field
		}

		return Result{
			Pipeline: g.Runner.Unstarted(ctx, snapshot),
		}, errors.Join(issues...)
	}

	snapshot.Params = resolved

	if definition.UsesPeriod {
		period := cmp.Or(
			report.Period,
			models.PeriodName(definition.DefaultPeriod),
		)

		from, to, periodErr := period.Range(snapshot.RunTime)
		if periodErr != nil {
			return Result{
				Pipeline: g.Runner.Unstarted(ctx, snapshot),
			}, fmt.Errorf(
				"report period: %w",
				periodErr,
			)
		}

		snapshot.Period = pipeline.Period{From: from, To: to}
	}

	if depErr := snapshot.LoadDependencies(
		ctx,
		g.Connections,
		g.Scripts,
	); depErr != nil {
		return Result{Pipeline: g.Runner.Unstarted(ctx, snapshot)}, depErr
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
		result.Files = append(result.Files, file)
	}

	return result, nil
}
