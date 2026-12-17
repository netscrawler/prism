package orchestrator

import (
	"context"
	"encoding/json"
	"time"

	"support_bot/internal/delivery/guard"
	"support_bot/internal/export/layout"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/runqueue"

	"github.com/google/uuid"
)

func (o *Orchestrator) view(
	ctx context.Context,
	prepared runqueue.PreparedRun,
	run *models.Run,
) *runqueue.ViewResult {
	run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "view_failed", "Не удалось сформировать живой дашборд."

	if prepared.Report == nil || prepared.Graph == nil {
		return nil
	}

	report := *prepared.Report

	report.RunID = run.ID

	result, err := o.generate(ctx, report, run, prepared.Graph)
	if ctx.Err() != nil || guard.Check(ctx) != nil {
		return nil
	}

	if err != nil {
		run.ErrorCode, run.Error = reportRunError(err)

		return nil
	}

	if prepared.Graph.OptionsParam != "" {
		return o.publishParameterOptions(
			ctx,
			run,
			prepared.Graph.OptionsParam,
			result.Pipeline,
		)
	}

	if !result.Approved {
		run.Status, run.Reason = models.RunStatusSkipped, models.RunReasonEvaluate
		run.ErrorCode, run.Error = "", ""

		return &runqueue.ViewResult{}
	}

	if o.artifacts == nil || result.Pipeline == nil ||
		len(result.Pipeline.Artifacts) != 1 {
		return nil
	}

	file := result.Pipeline.Artifacts[0]
	if file.Format != layout.FormatHTML || file.HTML == nil ||
		file.NodeID != prepared.Graph.ViewNode {
		return nil
	}

	clicks, err := json.Marshal(file.HTML.ClickMap)
	if err != nil {
		return nil
	}

	// До фиксации успешного запуска обычная очистка пропускает этот файл.
	if err := o.artifacts.Publish(
		ctx,
		run.ID,
		result.Pipeline.Artifacts,
		time.Now(),
	); err != nil {
		failArtifactPublication(run, err)

		return nil
	}

	if ctx.Err() != nil || guard.Check(ctx) != nil {
		return nil
	}

	run.Status, run.ErrorCode, run.Error = models.RunStatusSuccess, "", ""

	return &runqueue.ViewResult{
		ArtifactID:   file.ID,
		ScriptHashes: file.HTML.ScriptHashes,
		ClickMap:     clicks,
	}
}

func (o *Orchestrator) publishParameterOptions(
	ctx context.Context, run *models.Run, name string, result *pipeline.Result,
) *runqueue.ViewResult {
	if o.artifacts == nil || result == nil || result.Options == nil {
		return nil
	}

	body, err := json.Marshal(struct {
		Values []any `json:"values"`
	}{Values: result.Options})
	if err != nil {
		return nil
	}

	if o.maxResultBytes > 0 && int64(len(body)) > o.maxResultBytes {
		failArtifactPublication(run, errResultTooLarge)

		return nil
	}

	file := pipeline.Artifact{
		ID:          uuid.New(),
		RunID:       run.ID,
		NodeID:      runqueue.ParameterOptionsTarget(name),
		Format:      "json",
		Name:        "options.json",
		ContentType: "application/json",
		Bytes:       body,
	}
	if err := o.artifacts.Publish(
		ctx,
		run.ID,
		[]pipeline.Artifact{file},
		time.Now(),
	); err != nil {
		failArtifactPublication(run, err)

		return nil
	}

	if ctx.Err() != nil || guard.Check(ctx) != nil {
		return nil
	}

	run.Status, run.ErrorCode, run.Error = models.RunStatusSuccess, "", ""

	return &runqueue.ViewResult{ArtifactID: file.ID}
}
