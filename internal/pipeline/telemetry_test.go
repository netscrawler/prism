package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"support_bot/internal/collector"
	"support_bot/internal/dsl"
	"support_bot/internal/export/table"
	"support_bot/internal/metrics"
	"support_bot/internal/pipeline"
	"support_bot/internal/pkg/logger"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/require"
)

func TestRunReportsNodeObservations(t *testing.T) {
	const private = "private query and report value"

	var logs bytes.Buffer

	r := runner(
		t,
		pipeline.Config{Log: slog.New(slog.NewJSONHandler(&logs, nil))},
		nil,
	)
	histogram, ok := metrics.NodeDuration.WithLabelValues("xf.sql").(prometheus.Metric)
	require.True(t, ok)

	counter := metrics.NodeErrors.WithLabelValues("xf.sql", "sql_failed")
	beforeHistogram, beforeCounter := metricSample(
		t,
		histogram,
	), metricSample(
		t,
		counter,
	)
	_, err := r.Run(t.Context(), pipeline.Snapshot{
		RunID: uuid.UUID{73},
		DSL: dsl.Report{Title: private, Nodes: []dsl.Node{
			sqlNode("failed", "", "invalid syntax "+private),
			sqlNode("cancelled", "", "select * from failed", "failed"),
			sqlNode("unneeded", "", "select 1"),
			sink("cancelled"),
		}},
	})
	require.Error(t, err)

	afterHistogram, afterCounter := metricSample(
		t,
		histogram,
	), metricSample(
		t,
		counter,
	)
	require.Equal(t, beforeHistogram.GetHistogram().GetSampleCount()+1,
		afterHistogram.GetHistogram().GetSampleCount())
	require.InDelta(
		t,
		beforeCounter.GetCounter().GetValue()+1,
		afterCounter.GetCounter().GetValue(),
		0,
	)
	require.Equal(
		t,
		map[string]string{"component": "xf.sql"},
		metricLabels(afterHistogram),
	)
	require.Equal(
		t,
		map[string]string{"component": "xf.sql", "code": "sql_failed"},
		metricLabels(afterCounter),
	)

	require.NotContains(t, logs.String(), private)

	states := make(map[string]string)
	for record := range bytes.SplitSeq(bytes.TrimSpace(logs.Bytes()), []byte("\n")) {
		var line struct {
			RunID  uuid.UUID `json:"run_id"`
			NodeID string    `json:"node_id"`
			State  string    `json:"state"`
		}

		require.NoError(t, json.Unmarshal(record, &line))
		require.Equal(t, uuid.UUID{73}, line.RunID)
		require.NotContains(t, states, line.NodeID)

		states[line.NodeID] = line.State
	}

	require.Equal(t, map[string]string{
		"failed":    "failed",
		"cancelled": "cancelled",
		"unneeded":  "pruned",
		"sink":      "cancelled",
	}, states)
}

func TestSourceTimeoutReportsFailureAndNestedLog(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "pipeline.jsonl")
	previousLog := slog.Default()

	t.Cleanup(func() { slog.SetDefault(previousLog) })

	log, err := logger.Setup(
		logger.LogConfig{
			Format: "json",
			Output: []string{"file"},
			File:   logPath,
		},
	)
	require.NoError(t, err)

	sourceLog := log.With("module", "test source")
	fetcher := fakeSource(
		func(ctx context.Context, _ collector.SourceRequest) (*table.Table, error) {
			sourceLog.InfoContext(ctx, "nested source log")

			deadline, cancel := context.WithTimeout(ctx, time.Millisecond)
			defer cancel()

			<-deadline.Done()

			return nil, deadline.Err()
		},
	)
	r := runner(
		t,
		pipeline.Config{Log: log},
		map[string]collector.SourceFetcher{"src.http": fetcher},
	)
	counter := metrics.NodeErrors.WithLabelValues("src.http", "timeout")
	before := metricSample(t, counter).GetCounter().GetValue()
	sourceErrors := metrics.CollectorErrors.WithLabelValues(
		"src.http",
		"timeout",
	)
	beforeSourceErrors := metricSample(t, sourceErrors).GetCounter().GetValue()
	sourceDuration, ok := metrics.CollectorDuration.WithLabelValues("src.http").(prometheus.Metric)
	require.True(t, ok)

	beforeDuration := metricSample(t, sourceDuration).GetHistogram()
	result, err := r.Run(t.Context(), pipeline.Snapshot{
		RunID: uuid.UUID{47},
		DSL: dsl.Report{
			Nodes: []dsl.Node{httpSource("fetch", ""), sink("fetch")},
		},
	})
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.NoError(t, t.Context().Err())
	require.Equal(t, "failed", result.Telemetry[0].State)
	require.Equal(t, "timeout", result.Telemetry[0].Code)
	require.Equal(t, "cancelled", result.Telemetry[1].State)
	require.InDelta(
		t,
		beforeSourceErrors+1,
		metricSample(t, sourceErrors).GetCounter().GetValue(),
		0,
	)
	require.Equal(
		t, beforeDuration.GetSampleCount()+1,
		metricSample(t, sourceDuration).GetHistogram().GetSampleCount(),
	)
	require.InDelta(
		t,
		before+1,
		metricSample(t, counter).GetCounter().GetValue(),
		0,
	)

	records, err := os.ReadFile(logPath)
	require.NoError(t, err)

	var logCount int

	for record := range bytes.SplitSeq(bytes.TrimSpace(records), []byte("\n")) {
		require.Equal(t, 1, bytes.Count(record, []byte(`"run_id":`)))
		require.Equal(t, 1, bytes.Count(record, []byte(`"node_id":`)))

		var line struct {
			Message string    `json:"msg"`
			RunID   uuid.UUID `json:"run_id"`
			NodeID  string    `json:"node_id"`
		}

		require.NoError(t, json.Unmarshal(record, &line))
		require.Equal(t, uuid.UUID{47}, line.RunID)

		if line.Message == "nested source log" {
			require.Equal(t, "fetch", line.NodeID)

			logCount++
		}
	}

	require.Equal(t, 1, logCount)
}

func metricSample(t *testing.T, metric prometheus.Metric) *dto.Metric {
	t.Helper()

	sample := new(dto.Metric)
	require.NoError(t, metric.Write(sample))

	return sample
}

func metricLabels(sample *dto.Metric) map[string]string {
	labels := make(map[string]string, len(sample.GetLabel()))
	for _, label := range sample.GetLabel() {
		labels[label.GetName()] = label.GetValue()
	}

	return labels
}
