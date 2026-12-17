package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"support_bot/internal/component"
	"support_bot/internal/metrics"
	"support_bot/internal/models"
	"support_bot/internal/pkg/logger"
)

const (
	telemetryCancelled = "cancelled"
)

func (r *execution) nodeContext(
	ctx context.Context,
	nodeID string,
) context.Context {
	return logger.AppendCtx(
		ctx,
		slog.String("run_id", r.runID.String()),
		slog.String("node_id", nodeID),
	)
}

func (n graphNode) finishTelemetry(
	ctx context.Context,
	started time.Time,
	err error,
) {
	record := n.telemetry
	elapsed := time.Since(started)

	record.StartedAt = &started
	record.DurationMS = elapsed.Milliseconds()
	record.State = string(n.result.Status)

	switch {
	case errors.Is(err, context.DeadlineExceeded):
		record.State = string(Failed)
		if ctx.Err() != nil {
			record.State = telemetryCancelled
		}

		record.Code = "timeout"
		record.Message = "Истекло время выполнения узла."

	case errors.Is(err, context.Canceled):
		record.State = telemetryCancelled
		record.Code = telemetryCancelled
		record.Message = "Выполнение узла отменено."

	case err != nil:
		record.State = string(Failed)
		record.Code = "node_failed"

		if failure, ok := errors.AsType[*NodeError](err); ok {
			record.Code = failure.Code
		}

		record.Message = "Не удалось выполнить узел."

	case n.result.Status == Warned:
		record.Code = "assertion_failed"
		record.Message = "Проверка данных не пройдена."
	}

	if n.kind == component.Source {
		metrics.CollectorDuration.WithLabelValues(record.Component).
			Observe(elapsed.Seconds())

		if record.State == string(Failed) {
			metrics.CollectorErrors.WithLabelValues(record.Component, metrics.Reason(err)).
				Inc()
		}
	}

	for _, name := range slices.Sorted(maps.Keys(n.result.Tables)) {
		record.Tables = append(record.Tables, models.RunNodeTable{
			Name: name,
			Rows: len(n.result.Tables[name].Rows),
		})
	}
}

func (r *Runner) observeTelemetry(ctx context.Context, result *Result) {
	runLog := r.config.Log.With("run_id", result.RunID)
	for _, node := range result.Telemetry {
		if node.StartedAt != nil {
			metrics.NodeDuration.WithLabelValues(node.Component).
				Observe(float64(node.DurationMS) / float64(time.Second/time.Millisecond))
		}

		if node.State == string(Failed) {
			metrics.NodeErrors.WithLabelValues(node.Component, node.Code).Inc()
		}

		runLog.With("node_id", node.NodeID).
			InfoContext(ctx, "report node state",
				"component", node.Component, "state", node.State,
				"duration_ms", node.DurationMS, "code", node.Code,
			)
	}
}
