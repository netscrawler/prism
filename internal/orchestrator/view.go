package orchestrator

import (
	"context"
	"encoding/json"
	"time"

	"support_bot/internal/delivery/guard"
	"support_bot/internal/export/layout"
	"support_bot/internal/models"
	"support_bot/internal/runqueue"
)

func (o *Orchestrator) view(
	ctx context.Context,
	prepared runqueue.PreparedRun,
	run *models.Run,
) *runqueue.ViewResult {
	run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "view_failed", "Не удалось сформировать живой дашборд."

	if prepared.Report == nil || prepared.Graph == nil ||
		prepared.Graph.ViewNode == "" {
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
