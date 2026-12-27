package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"prism/internal/collector"
	"prism/internal/delivery/guard"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/runqueue"
)

func (o *Orchestrator) preview(
	ctx context.Context,
	prepared runqueue.PreparedRun,
	run *models.Run,
) {
	run.Status, run.ErrorCode, run.Error = models.RunStatusFailed, "preview_failed", "Не удалось сформировать предпросмотр."

	if o.artifacts == nil || o.previewer == nil || prepared.Graph == nil {
		return
	}

	snapshot := *prepared.Graph

	snapshot.RunID = run.ID

	result, err := o.previewer.Preview(ctx, snapshot, prepared.PreviewNode)

	run.Nodes = result.Telemetry

	if err != nil {
		if isRunLimit(err) {
			failArtifactPublication(run, err)
		} else if node, ok := errors.AsType[*pipeline.NodeError](err); ok &&
			node.NodeID == prepared.PreviewNode && errors.Is(node, collector.ErrPostgresSyntax) {
			run.ErrorCode, run.Error = "postgres_syntax_error", "Синтаксическая ошибка запроса PostgreSQL."
		}

		return
	}

	data, err := json.Marshal(result)
	if err != nil {
		return
	}

	if o.maxResultBytes > 0 && int64(len(data)) > o.maxResultBytes {
		failArtifactPublication(run, errResultTooLarge)

		return
	}

	if err := guard.Check(ctx); err != nil {
		return
	}

	// A stable ID lets the download endpoint recognize expiry after file cleanup.
	file := pipeline.Artifact{
		ID:          run.ID,
		RunID:       run.ID,
		NodeID:      prepared.PreviewNode,
		Format:      "json",
		Name:        "preview.json",
		ContentType: "application/json",
		Bytes:       data,
	}

	if err := o.artifacts.Publish(
		ctx,
		run.ID,
		[]pipeline.Artifact{file},
		time.Now().Add(runqueue.PreviewRetention),
	); err != nil {
		failArtifactPublication(run, err)

		return
	}

	run.Status, run.ErrorCode, run.Error = models.RunStatusSuccess, "", ""
}
