package runqueue

import (
	"testing"
	"time"

	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
	"github.com/stretchr/testify/require"
)

func TestEnqueueRejectsFullAndBusyWithoutAborting(t *testing.T) {
	t.Parallel()

	const limit = 100

	testCases := []struct {
		name  string
		count int64
		want  error
	}{
		{name: "101st", count: limit, want: ErrQueueFull},
		{name: "second production", count: 1, want: ErrBusy},
	}

	for _, test := range testCases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			pool := newQueueMock(t)
			reportID := pgtype.UUID{Bytes: uuid.New(), Valid: true}

			pool.ExpectBegin()
			pool.ExpectExec("select pg_advisory_xact_lock").
				WillReturnResult(pgxmock.NewResult("SELECT", 1))
			pool.ExpectQuery("select count\\(\\*\\) from runs where state = 'queued'").
				WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(test.count))

			if test.count < limit {
				pool.ExpectExec("insert into runs").
					WithArgs(pgxmock.AnyArg(), "cron", reportID, (*string)(nil), (*int64)(nil),
						pgtype.UUID{}, (*string)(nil), (*int32)(nil), (*int32)(nil), pgtype.Timestamptz{}, []byte(nil)).
					WillReturnResult(pgxmock.NewResult("INSERT", 0))
			}

			pool.ExpectCommit()

			ctx := t.Context()
			tx, err := pool.Begin(ctx)
			require.NoError(t, err)

			queue := New(pool, 2, limit, 5*time.Minute, 10*time.Minute)
			id, err := queue.Enqueue(ctx, sqlcgen.New(tx), sqlcgen.Run{
				Kind: "cron", ReportID: reportID,
			})
			require.ErrorIs(t, err, test.want)
			require.Equal(t, uuid.Nil, id)
			require.NoError(t, tx.Commit(ctx))
		})
	}
}

func TestClaimAppliesCapacityFIFOAndViewQuota(t *testing.T) {
	t.Parallel()

	pool := newQueueMock(t)
	queue := New(pool, 2, 100, 5*time.Minute, 10*time.Minute)
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	timer := func() time.Time { return now }

	expectClaim := func() *pgxmock.ExpectedQuery {
		pool.ExpectBegin()
		pool.ExpectExec("select pg_advisory_xact_lock").
			WillReturnResult(pgxmock.NewResult("SELECT", 1))

		return pool.ExpectQuery(
			"(?s)count\\(\\*\\).*count\\(\\*\\) filter.*kind <> 'view'.*order by queued.created_at, queued.id.*for update of queued skip locked",
		).WithArgs(
			pgtype.Timestamptz{Time: now, Valid: true},
			pgtype.Timestamptz{Time: now.Add(5 * time.Minute), Valid: true},
			pgtype.Timestamptz{Time: now.Add(-10 * time.Minute), Valid: true},
			int64(2),
			int64(1),
		)
	}

	first, second := uuid.New(), uuid.New()
	for _, pick := range []struct {
		id   uuid.UUID
		kind string
	}{
		{id: first, kind: "view"},
		{id: second, kind: "cron"},
	} {
		expectClaim().WillReturnRows(mockRunningRun(pick.id, pick.kind, now))
		pool.ExpectCommit()

		run, err := queue.Claim(t.Context(), timer)
		require.NoError(t, err)
		require.Equal(t, pick.id, uuid.UUID(run.ID.Bytes))
		require.Equal(t, pick.kind, run.Kind)
		require.Equal(t, now.Add(5*time.Minute), run.DeadlineAt.Time)
	}

	expectClaim().WillReturnError(pgx.ErrNoRows)
	pool.ExpectRollback()

	_, err := queue.Claim(t.Context(), timer)
	require.ErrorIs(t, err, pgx.ErrNoRows)
}

func mockRunningRun(
	id uuid.UUID,
	kind string,
	started time.Time,
) *pgxmock.Rows {
	moment := pgtype.Timestamptz{Time: started, Valid: true}

	return pgxmock.NewRows([]string{
		"id",
		"kind",
		"state",
		"report_id",
		"report_name",
		"report_revision",
		"author_id",
		"author_login",
		"cron_id",
		"event_type",
		"scheduled_at",
		"created_at",
		"started_at",
		"finished_at",
		"deadline_at",
		"error_code",
		"error_message",
		"skip_reason",
		"snapshot",
		"data_hash",
		"view_cancel_requested_at",
		"dataset_id", "dataset_version", "dataset_name",
	}).AddRow(
		pgtype.UUID{
			Bytes: id,
			Valid: true,
		}, kind, "running", pgtype.UUID{}, nil, nil, pgtype.UUID{},
		nil, nil, nil, pgtype.Timestamptz{}, moment, moment, pgtype.Timestamptz{},
		pgtype.Timestamptz{
			Time:  started.Add(5 * time.Minute),
			Valid: true,
		}, nil, nil, nil, nil, nil, pgtype.Timestamptz{}, pgtype.UUID{}, nil, nil,
	)
}

func newQueueMock(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()

	pool, err := pgxmock.NewPool()
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	t.Cleanup(func() { require.NoError(t, pool.ExpectationsWereMet()) })

	return pool
}
