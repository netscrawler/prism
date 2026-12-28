package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"time"

	"prism/internal/component"
	"prism/internal/export/browser"
	"prism/internal/metrics"
	"prism/internal/models"
	"prism/internal/pkg/logger"
	"prism/internal/pkg/secret"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

const (
	telemetryCancelled = "cancelled"
)

var missingColumn = regexp.MustCompile(
	`^Binder Error: Referenced column "([A-Za-z_][A-Za-z0-9_]{0,62})" not found in FROM clause!(?:\n|$)`,
)

func missingColumnName(err error) string {
	binder, ok := errors.AsType[*duckdb.Error](err)
	if !ok || binder.Type != duckdb.ErrorTypeBinder {
		return ""
	}

	match := missingColumn.FindStringSubmatch(binder.Msg)
	if len(match) != 2 || secret.Redact(match[1]) != match[1] {
		return ""
	}

	return match[1]
}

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

	failure, _ := errors.AsType[*NodeError](err)
	if failure != nil {
		record.FailedFormat = string(failure.Format)
	}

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
		record.Message = "Не удалось выполнить узел."

		if failure != nil {
			record.Code = failure.Code
			if errors.Is(failure, browser.ErrUnavailable) {
				record.Code = "renderer_unavailable"
			}

			switch failure.Code {
			case "sql_failed":
				record.MissingColumn = missingColumnName(failure)
			case "cross_join_limit":
				record.Message = failure.Message
			}
		}

	case n.result.Status == Warned && n.node.Component == component.DatasetSource:
		record.Code = "dataset_stale"
		record.Message = DatasetStaleWarning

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
