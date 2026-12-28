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
	snapshot.SampleSource = prepared.Sample != nil

	if prepared.SampleInputs != nil {
		snapshot.SampleInputs = make(
			map[string][]byte,
			len(prepared.SampleInputs),
		)
		for _, node := range snapshot.DSL.Nodes {
			input, ok := prepared.SampleInputs[node.ID]
			if !ok {
				continue
			}

			data := o.samples.lookup(input, time.Now())
			if data == nil {
				run.ErrorCode, run.Error = "sample_unavailable", "Выборка источника недоступна."
				run.Nodes = []models.RunNodeTelemetry{{
					NodeID: node.ID, Component: node.Component,
					State: string(pipeline.Failed), Code: run.ErrorCode,
				}}

				return
			}

			snapshot.SampleInputs[node.ID] = data
		}
	}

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

	artifact := struct {
		pipeline.PreviewResult

		Sample *sampleInfo `json:"sample,omitempty"`
	}{PreviewResult: result}
	if prepared.Sample != nil {
		if result.Source == nil {
			return
		}

		artifact.Sample = &sampleInfo{
			RowCount:  len(result.Source.Rows),
			Truncated: len(result.Source.Rows) < result.Source.RowCount,
			ExpiresAt: time.Now().Add(sampleLifetime),
		}
	}

	data, err := json.Marshal(artifact)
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

	var key runqueue.SampleInput

	if prepared.Sample != nil {
		rows, encodeErr := json.Marshal(result.Source)
		if encodeErr != nil {
			return
		}

		key = runqueue.SampleInput{RunID: run.ID, Scope: *prepared.Sample}
		key.Scope.Mode = ""

		if !o.samples.store(key, rows, artifact.Sample.ExpiresAt) {
			run.ErrorCode, run.Error = "sample_memory_limit", "Недостаточно памяти для выборки источника."

			return
		}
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
		if prepared.Sample != nil {
			o.samples.remove(key)
		}

		failArtifactPublication(run, err)

		return
	}

	run.Status, run.ErrorCode, run.Error = models.RunStatusSuccess, "", ""
}
