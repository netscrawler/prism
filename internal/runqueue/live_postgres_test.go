package runqueue

import (
	"testing"
	"time"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/params"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresLiveViewSharesAndRefreshesResults(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := New(pool, 2, 10, time.Minute, time.Minute)
	ctx := t.Context()
	run := sqlcgen.Run{
		ReportID:       pgtype.UUID{Bytes: uuid.New(), Valid: true},
		ReportRevision: new(int64(1)),
	}
	filter := ViewFilter{
		NodeID: "dashboard",
		TTL:    10 * time.Minute,
		Params: params.Values{"region": "north"},
	}
	accept := func(candidate sqlcgen.Run) (ViewAdmission, error) {
		var reply ViewAdmission

		err := db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
			var err error

			reply, err = queue.EnqueueView(ctx, tx, candidate, filter)

			return err
		})

		return reply, err
	}

	type requestResult struct {
		reply  ViewAdmission
		author pgtype.UUID
		err    error
	}

	const viewers = 4

	start := make(chan struct{})
	replies := make(chan requestResult, viewers)

	for range viewers {
		candidate := run

		candidate.AuthorID = pgtype.UUID{Bytes: uuid.New(), Valid: true}

		go func() {
			<-start

			reply, err := accept(candidate)
			replies <- requestResult{reply, candidate.AuthorID, err}
		}()
	}

	close(start)

	var firstRun uuid.UUID

	for range viewers {
		response := <-replies
		require.NoError(t, response.err)
		require.True(t, response.reply.Refreshing)
		require.Equal(t, uuid.Nil, response.reply.ResultID)

		if response.reply.RunID != uuid.Nil {
			require.Equal(t, uuid.Nil, firstRun, "только автор получает ID")

			firstRun = response.reply.RunID
			run.AuthorID = response.author
		}
	}

	require.NotEqual(t, uuid.Nil, firstRun)

	var count int

	require.NoError(
		t,
		pool.QueryRow(ctx, "select count(*) from runs where kind = 'view'").
			Scan(&count),
	)
	require.Equal(t, 1, count)

	require.NoError(t, db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		_, err := queue.Enqueue(ctx, tx, sqlcgen.Run{
			Kind: string(
				models.RunKindWeb,
			),
			ReportID: run.ReportID,
			AuthorID: run.AuthorID,
		})

		return err
	}))

	_, err := pool.Exec(
		ctx,
		"update runs set state = 'running' where id = $1",
		firstRun,
	)
	require.NoError(t, err)
	require.NoError(t, db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		runID := pgtype.UUID{Bytes: firstRun, Valid: true}
		finished := pgtype.Timestamptz{Time: time.Now(), Valid: true}
		artifactID := pgtype.UUID{Bytes: uuid.New(), Valid: true}

		if insertErr := tx.InsertArtifact(ctx, sqlcgen.InsertArtifactParams{
			ID: artifactID, RunID: runID, ExportNode: filter.NodeID,
			Format: "html", Name: "dashboard.html", ContentType: "text/html",
			ExpiresAt: finished,
		}); insertErr != nil {
			return insertErr
		}

		if _, finishErr := tx.FinishRunningRun(
			ctx,
			sqlcgen.FinishRunningRunParams{
				ID:         runID,
				State:      string(models.RunStatusSuccess),
				FinishedAt: finished,
			},
		); finishErr != nil {
			return finishErr
		}

		_, publishErr := tx.PublishLiveResult(
			ctx,
			sqlcgen.PublishLiveResultParams{
				RunID: runID, Finished: finished,
				ArtifactID: artifactID,
			},
		)

		return publishErr
	}))

	other := run

	other.AuthorID = pgtype.UUID{Bytes: uuid.New(), Valid: true}

	cached, err := accept(other)
	require.NoError(t, err)
	require.False(t, cached.Refreshing)
	require.False(t, cached.GeneratedAt.IsZero())
	require.Equal(t, uuid.Nil, cached.RunID)
	require.NotEqual(t, uuid.Nil, cached.ResultID)
	require.NotEqual(t, firstRun, cached.ResultID)

	preflight, found, err := queue.LookupView(
		ctx,
		sqlcgen.New(pool),
		other,
		filter,
	)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, cached, preflight)

	_, err = pool.Exec(
		ctx,
		"update live_results set created_at = created_at - interval '11 minutes' where id = $1",
		cached.ResultID,
	)
	require.NoError(t, err)

	_, found, err = queue.LookupView(ctx, sqlcgen.New(pool), run, filter)
	require.NoError(t, err)
	require.False(t, found)

	refresh, err := accept(run)
	require.NoError(t, err)
	require.True(t, refresh.Refreshing)
	require.NotEqual(t, uuid.Nil, refresh.RunID)
	require.NotEqual(t, firstRun, refresh.RunID)
	require.Equal(t, cached.ResultID, refresh.ResultID)

	preflight, found, err = queue.LookupView(
		ctx,
		sqlcgen.New(pool),
		other,
		filter,
	)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(
		t,
		ViewAdmission{
			Refreshing: true,
			PendingRun: refresh.RunID,
			ResultID:   cached.ResultID,
		},
		preflight,
	)

	_, err = pool.Exec(
		ctx,
		"update runs set state = 'cancelled' where id = $1",
		refresh.RunID,
	)
	require.NoError(t, err)

	retry, err := accept(run)
	require.NoError(t, err)
	require.NotEqual(t, refresh.RunID, retry.RunID)
	require.Equal(t, cached.ResultID, retry.ResultID)

	other.ReportRevision = new(int64(2))

	changed, err := accept(other)
	require.NoError(t, err)
	require.True(t, changed.Refreshing)
	require.NotEqual(t, uuid.Nil, changed.RunID)
	require.NotEqual(t, retry.RunID, changed.RunID)
	require.Equal(t, uuid.Nil, changed.ResultID)
}

func TestViewKeyUsesEffectiveTypedFilters(t *testing.T) {
	t.Parallel()

	reportID := uuid.New()
	start := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	period := &models.ResolvedPeriod{
		From:   start,
		To:     start.Add(24 * time.Hour),
		TZ:     "UTC",
		Preset: models.PeriodToday,
	}
	filter := ViewFilter{
		NodeID: "dashboard", Period: period,
		Params: params.Values{"id": int64(9007199254740993), "from": start},
	}
	initial, err := viewKey(reportID, 1, filter)
	require.NoError(t, err)

	offset := time.FixedZone("MSK", 3*60*60)

	filter.Period = &models.ResolvedPeriod{
		From: start.In(offset),
		To:   period.To.In(offset),
		TZ:   period.TZ,
	}
	filter.Params = params.Values{
		"from": start.In(offset),
		"id":   int64(9007199254740993),
	}

	same, err := viewKey(reportID, 1, filter)
	require.NoError(t, err)
	require.Equal(t, initial, same)

	filter.Params["id"] = int64(9007199254740992)

	changed, err := viewKey(reportID, 1, filter)
	require.NoError(t, err)
	require.NotEqual(t, initial, changed)
}
