package orchestrator

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"support_bot/internal/artifact"
	"support_bot/internal/collector"
	"support_bot/internal/export/layout"
	"support_bot/internal/export/table"
	"support_bot/internal/generator"
	"support_bot/internal/models"
	"support_bot/internal/pipeline"
	"support_bot/internal/processor/duck"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type resultGenerator struct{ result generator.Result }

func (g resultGenerator) Execute(
	context.Context, models.Report, *pipeline.Snapshot,
) (generator.Result, error) {
	return g.result, nil
}

func TestOversizedResultStopsBeforeDelivery(t *testing.T) {
	const mib = 1 << 20

	first := make([]byte, 100*mib)
	second := make([]byte, mib)
	log := slog.New(slog.DiscardHandler)
	o := &Orchestrator{
		log: log,
		gen: resultGenerator{generator.Result{
			Approved: true,
			Pipeline: &pipeline.Result{
				Artifacts: []pipeline.Artifact{{Bytes: first}, {Bytes: second}},
			},
		}},
	}
	o.SetArtifactStorage(nil, 0, 100*mib)

	chatID := int64(11)
	report := goodReport(smbRcpt("unused"))
	run := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindTest,
		&chatID,
		nil,
	)
	require.Equal(t, models.RunStatusFailed, run.Status)
	require.Equal(t, "result_too_large", run.ErrorCode)

	data, run, err := o.generateFile(
		t.Context(),
		report,
		models.RunKindPublic,
		nil,
	)
	require.ErrorIs(t, err, errResultTooLarge)
	require.Nil(t, data.Data)
	require.Equal(t, "result_too_large", run.ErrorCode)
}

func TestWorkspaceLimitStopsBeforeDelivery(t *testing.T) {
	const limit = 8

	root := t.TempDir()
	log := slog.New(slog.DiscardHandler)
	runID := uuid.New()
	path := filepath.Join(root, runID.String())
	source := graphSource(
		func(context.Context, collector.SourceRequest) (*table.Table, error) {
			// Write more than the limit during a run that finishes before the monitor tick.
			return &sourceTable, os.WriteFile(
				filepath.Join(path, "spill"),
				[]byte("123456789"),
				0o600,
			)
		},
	)
	runner, err := pipeline.New(
		pipeline.Config{
			Workdir: root, DedicatedWorkdir: true, WorkspaceMaxBytes: limit,
			DuckDB: duck.Config{Threads: 1}, Log: log,
		},
		map[string]collector.SourceFetcher{"src.http": source},
	)
	require.NoError(t, err)

	o := &Orchestrator{
		gen: generator.New(1, log, generator.Graph{Runner: runner}),
		log: log,
	}
	report := reportFixture("true", layout.FormatCSV, smbRcpt("unused"))

	report.RunID = runID

	run := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindTelegram,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusFailed, run.Status)
	require.Equal(t, "workspace_limit_exceeded", run.ErrorCode)
	require.NoDirExists(t, path)
}

func TestPostgresSkippedRunDoesNotPublishArtifacts(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	storage := artifact.NewStore(pool, t.TempDir(), 1024)
	require.NoError(t, storage.Prepare())

	log := slog.New(slog.DiscardHandler)
	o := &Orchestrator{
		log: log,
		gen: resultGenerator{
			generator.Result{
				Approved: true,
				Files: []models.Data{
					models.NewArtifactData(
						layout.FormatCSV,
						"out.csv",
						[]byte("row"),
					),
				},
				Pipeline: &pipeline.Result{
					Artifacts: []pipeline.Artifact{
						{Format: layout.FormatCSV, Bytes: []byte("row")},
					},
				},
			},
		},
	}
	o.SetArtifactStorage(storage, time.Hour, 100)

	report := models.Report{RunID: uuid.New()}
	run := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindCron,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusSkipped, run.Status)
	require.Equal(t, "no_recipients", run.Reason)

	var count int

	require.NoError(
		t,
		pool.QueryRow(t.Context(), "select count(*) from artifacts").
			Scan(&count),
	)
	require.Zero(t, count)
}

func TestPostgresEvaluationAndDedupDoNotPublishArtifacts(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	storage := artifact.NewStore(pool, t.TempDir(), 1024)
	require.NoError(t, storage.Prepare())

	o, recorder := newRunOrch(t, nil)
	o.SetArtifactStorage(storage, time.Hour, 1024)

	o.snd = nil

	file := reportFixture("false", layout.FormatCSV)

	file.RunID = uuid.New()

	data, web, err := o.generateFile(t.Context(), file, models.RunKindWeb, nil)
	require.ErrorIs(t, err, models.ErrNotFound)
	require.Equal(t, models.RunStatusSkipped, web.Status)
	require.Equal(t, "evaluate", web.Reason)
	require.Nil(t, data.Data)

	recorder.prevOK = true
	recorder.prevHash = pipeline.HashFinal(
		map[string]*table.Table{"q1": &sourceTable},
	)

	report := goodReport(smbRcpt("unused"))

	report.Dedup = true
	report.RunID = uuid.New()

	run := o.generateAndDeliver(
		t.Context(),
		report,
		models.RunKindManual,
		nil,
		nil,
	)
	require.Equal(t, models.RunStatusSkipped, run.Status)
	require.Equal(t, models.RunReasonDuplicate, run.Reason)

	var count int

	require.NoError(
		t,
		pool.QueryRow(t.Context(), "select count(*) from artifacts").
			Scan(&count),
	)
	require.Zero(t, count)
}
