package orchestrator

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"prism/internal/artifact"
	"prism/internal/collector"
	"prism/internal/export/layout"
	"prism/internal/export/table"
	"prism/internal/generator"
	"prism/internal/models"
	"prism/internal/pipeline"
	"prism/internal/processor/duck"
	"prism/internal/testpostgres"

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
		gen: &generator.Generator{Runner: runner},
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

func TestStorageBatchOnlyFinalInputs(t *testing.T) {
	inputs := map[string]*table.Table{
		"a/b":     &sourceTable,
		"_meta":   &sourceTable,
		"_params": &sourceTable,
	}
	graph := &pipeline.Result{
		Nodes: map[string]*pipeline.NodeResult{
			"first": {
				Inputs: inputs,
			},
			"second": {Inputs: inputs},
			"middle": {Inputs: inputs},
		},
		Artifacts: []pipeline.Artifact{
			{NodeID: "first", Format: layout.FormatCSV},
			{NodeID: "first", Format: layout.FormatHTML},
			{NodeID: "second", Format: layout.FormatCSV},
		},
	}
	batch, err := storageBatch(t.Context(), graph, 0)
	require.NoError(t, err)
	require.Len(t, graph.Artifacts, 3)
	require.Len(t, batch, 5)

	_, err = storageBatch(t.Context(), graph, int64(len(batch[3].Bytes)))
	require.ErrorIs(t, err, errResultTooLarge)

	for i, name := range []string{"first", "second"} {
		require.Equal(t, name, batch[i+3].NodeID)
		require.Equal(t, "a/b", batch[i+3].Name)
		require.EqualValues(t, artifact.TableFormat, batch[i+3].Format)
	}
}

func TestPostgresRunTableQuota(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	o, _ := newRunOrch(t, nil)
	report := goodReport(smbRcpt("ok"))

	report.RunID = uuid.New()

	path := t.TempDir()
	publicStore := artifact.NewStore(pool, path, 1024)
	require.NoError(t, publicStore.Prepare())
	o.SetArtifactStorage(publicStore, time.Hour, 1024)

	file, _, err := o.generateFile(ctx, report, models.RunKindPublic, nil)
	require.NoError(t, err)

	size := int64(file.Data.Len())
	data, err := artifact.NewTable(ctx, "export", "q1", &sourceTable, 1024)
	require.NoError(t, err)

	batch := size + int64(len(data.Bytes))
	usage := func(wantCount int, wantBytes int64) {
		var (
			count int
			used  int64
		)

		require.NoError(
			t,
			pool.QueryRow(ctx, "select (select count(*) from artifacts),used_bytes from storage_usage").
				Scan(&count, &used),
		)
		require.Equal(t, wantCount, count)
		require.Equal(t, wantBytes, used)
	}

	usage(0, 0)

	for _, tc := range []struct {
		maxResult, maxStorage int64
		code                  string
	}{{batch - 1, batch, "result_too_large"}, {batch, batch - 1, "storage_full"}, {batch, batch, ""}} {
		storage := artifact.NewStore(pool, path, tc.maxStorage)
		require.NoError(t, storage.Prepare())
		o.SetArtifactStorage(storage, time.Hour, tc.maxResult)

		report.RunID = uuid.New()

		run := o.generateAndDeliver(ctx, report, models.RunKindManual, nil, nil)
		require.Equal(t, tc.code, run.ErrorCode)

		if tc.code != "" {
			require.Equal(t, models.RunStatusFailed, run.Status)
			usage(0, 0)

			continue
		}

		require.Equal(t, models.RunStatusSuccess, run.Status)
		usage(2, batch)

		_, err = pool.Exec(ctx, "update artifacts set expires_at=now()")
		require.NoError(t, err)

		deleted, err := storage.Cleanup(ctx)
		require.NoError(t, err)
		require.EqualValues(t, 2, deleted)
		usage(0, 0)
	}
}

func TestPostgresRunTableCancelledWhileEncoding(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	storage := artifact.NewStore(pool, t.TempDir(), 1024)
	require.NoError(t, storage.Prepare())

	o := &Orchestrator{}
	o.SetArtifactStorage(storage, time.Hour, 1024)

	ctx, cancel := context.WithCancel(t.Context())

	defer cancel()

	data := table.Table{
		Columns: sourceTable.Columns,
		Rows:    [][]any{{cancelCell{cancel}}, {"second"}},
	}
	graph := &pipeline.Result{
		Nodes: map[string]*pipeline.NodeResult{
			"out": {Inputs: map[string]*table.Table{"q": &data}},
		},
		Artifacts: []pipeline.Artifact{
			{
				NodeID: "out",
				Format: layout.FormatCSV,
				Name:   "report.csv",
				Bytes:  []byte("report"),
			},
		},
	}
	id := uuid.New()
	require.NoError(
		t,
		o.publishArtifacts(ctx, id, generator.Result{Pipeline: graph}),
	)
	require.ErrorIs(t, ctx.Err(), context.Canceled)

	var formats []string

	require.NoError(
		t,
		pool.QueryRow(t.Context(), "select array_agg(format) from artifacts where run_id=$1", id).
			Scan(&formats),
	)
	require.ElementsMatch(t, []string{"csv", artifact.TableFormat}, formats)
}

type cancelCell struct{ cancel context.CancelFunc }

func (c cancelCell) MarshalJSON() ([]byte, error) {
	c.cancel()

	return []byte(`"first"`), nil
}
