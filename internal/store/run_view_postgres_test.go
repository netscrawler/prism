package store_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"support_bot/internal/artifact"
	"support_bot/internal/db"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/generator"
	"support_bot/internal/orchestrator"
	"support_bot/internal/pipeline"
	"support_bot/internal/runqueue"
	"support_bot/internal/service"
	"support_bot/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

const (
	viewReportDSL = `{
	"schema_version":2, "name":"scheduled", "title":"Live test", "uses_period":false,
	"evaluation":"true", "dedup":true, "live":{"enabled":true},
	"nodes":[
		{"id":"orders","output":"orders","component":"xf.sql","properties":{"sql":"SELECT 7 AS value"}},
		{"id":"dashboard","component":"snk.report","inputs":["orders"],"properties":{
			"title":"Live dashboard","formats":["html","csv"],"layout":{
				"page":{"orientation":"portrait"},
				"rows":[{"blocks":[{"id":"orders","type":"table","w":12,"table":"orders"}]}]
			}
		}}
	]
}`
)

func TestPostgresQueuedViewPublishesOnlyLiveResult(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name       string
		wantState  string
		wantCode   string
		evaluation string
		revoke     bool
	}{
		{name: "html", wantState: "succeeded", evaluation: "true"},
		{name: "no data", wantState: "skipped", evaluation: "false"},
		{name: "access revoked before publication", wantState: "cancelled", wantCode: "report_unavailable", evaluation: "true", revoke: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			pool, _, snapshots, reportID := queuedReport(t)
			ctx := t.Context()
			queue := runqueue.New(pool, 2, 10, time.Minute, time.Minute)
			storage := artifact.NewStore(pool, t.TempDir(), 1<<20)
			require.NoError(t, storage.Prepare())

			log := slog.New(slog.DiscardHandler)
			graph, err := pipeline.New(
				pipeline.Config{Workdir: t.TempDir(), Log: log},
				nil,
			)
			require.NoError(t, err)

			gen := generator.New(1, log, generator.Graph{Runner: graph})
			o := orchestrator.New(
				nil,
				nil,
				nil,
				gen,
				nil,
				snapshotRecorder{},
				log,
			)
			o.SetArtifactStorage(storage, 24*time.Hour, 1<<20)

			author := pgtype.UUID{Bytes: uuid.New(), Valid: true}
			report := pgtype.UUID{Bytes: reportID, Valid: true}
			dsl := strings.Replace(
				viewReportDSL,
				`"evaluation":"true"`,
				`"evaluation":"`+tt.evaluation+`"`,
				1,
			)

			_, err = pool.Exec(
				ctx,
				"update reports set dsl = $2, all_access = true where id = $1",
				report,
				dsl,
			)
			require.NoError(t, err)

			_, err = pool.Exec(
				ctx,
				"insert into accounts(id,login,display_name,source,role,password_hash) values ($1,'viewer','Viewer','local','viewer','unused')",
				author,
			)
			require.NoError(t, err)

			_, err = pool.Exec(
				ctx,
				"insert into dedup_state(report_id,hash) values ($1,'unchanged')",
				report,
			)
			require.NoError(t, err)

			filter := runqueue.ViewFilter{
				NodeID: "dashboard",
				TTL:    10 * time.Minute,
			}

			var (
				run sqlcgen.Run
				id  uuid.UUID
			)

			require.NoError(
				t,
				db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
					row, loadErr := tx.GetReportRowByID(ctx, report)
					if loadErr != nil {
						return loadErr
					}

					raw, buildErr := snapshots.Build(
						ctx,
						tx,
						row,
						store.RunSnapshotOptions{
							Channel:  "view",
							ViewNode: filter.NodeID,
							Base:     time.Now(),
						},
					)
					if buildErr != nil {
						return buildErr
					}

					run = sqlcgen.Run{
						ReportID:       report,
						ReportRevision: &row.Revision,
						AuthorID:       author,
						Snapshot:       raw,
					}

					result, acceptErr := queue.EnqueueView(ctx, tx, run, filter)

					id = result.RunID

					return acceptErr
				}),
			)

			var snap runqueue.Snapshot

			require.NoError(t, json.Unmarshal(run.Snapshot, &snap))
			require.Equal(t, "dashboard", snap.ViewNode)
			require.Empty(t, snap.Recipients)
			require.Empty(t, snap.RecipientIDs)

			q := sqlcgen.New(pool)
			checks := 0
			queue.SetRunPreparer(o.PrepareQueuedRun(
				func(ctx context.Context, tx *sqlcgen.Queries, job sqlcgen.Run) (runqueue.PreparedRun, error) {
					return snapshots.Load(
						ctx,
						tx,
						job,
						service.AuthorizeRunAuthor,
					)
				},
				func(ctx context.Context, job sqlcgen.Run, chat *int64) error {
					checks++
					if tt.revoke && checks == 2 {
						if _, revokeErr := pool.Exec(
							ctx,
							"update reports set all_access = false where id = $1",
							report,
						); revokeErr != nil {
							return revokeErr
						}
					}

					return service.AuthorizeRun(ctx, q, job, chat)
				},
			))
			awaitQueuedRun(t, pool, queue, tt.wantState, tt.wantCode)

			var (
				hash                         string
				versions, intents, telemetry int
			)

			require.NoError(t, pool.QueryRow(ctx, `
				select hash, (select count(*) from dashboard_versions), (select count(*) from delivery_intents),
				       (select count(*) from run_node_telemetry where run_id = $1)
				from dedup_state where report_id = $2
			`, id, report).Scan(&hash, &versions, &intents, &telemetry))
			require.Equal(t, "unchanged", hash)
			require.Zero(t, versions)
			require.Zero(t, intents)
			require.Equal(t, 2, telemetry)

			cached, found, err := queue.LookupView(ctx, q, run, filter)
			require.NoError(t, err)

			if tt.revoke {
				require.False(t, found)

				return
			}

			require.True(t, found)
			require.False(t, cached.Refreshing)
			require.Equal(t, tt.evaluation == "false", cached.NoData)

			var (
				artifactID       pgtype.UUID
				expiry, finished time.Time
			)

			require.NoError(t, pool.QueryRow(ctx, `
				select l.artifact_id, l.expires_at, r.finished_at
				from live_results l join runs r on r.id = l.run_id where l.id = $1
			`, cached.ResultID).Scan(&artifactID, &expiry, &finished))
			require.Equal(t, !cached.NoData, artifactID.Valid)
			require.Equal(t, filter.TTL+time.Hour, expiry.Sub(finished))

			if cached.NoData {
				return
			}

			runID := pgtype.UUID{Bytes: id, Valid: true}
			file, err := q.GetRunArtifact(
				ctx,
				sqlcgen.GetRunArtifactParams{RunID: runID, ID: artifactID},
			)
			require.NoError(t, err)
			require.Equal(t, expiry, file.ExpiresAt.Time)
			require.Equal(t, "html", file.Format)

			handle, err := storage.Open(file, time.Now())
			require.NoError(t, err)

			data, err := io.ReadAll(handle)
			require.NoError(t, handle.Close())
			require.NoError(t, err)
			require.Contains(t, string(data), "Live dashboard")

			_, err = q.GetRunArtifactForDownload(
				ctx,
				sqlcgen.GetRunArtifactForDownloadParams{
					RunID:      runID,
					ArtifactID: artifactID,
					RetentionCutoff: pgtype.Timestamptz{
						Time:  time.Now().Add(-time.Hour),
						Valid: true,
					},
					AccountID:  author,
					Privileged: true,
				},
			)
			require.ErrorIs(t, err, pgx.ErrNoRows)
		})
	}
}
