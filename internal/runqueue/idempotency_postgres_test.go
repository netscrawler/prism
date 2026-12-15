package runqueue_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/runqueue"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresIdempotentRunAcceptance(t *testing.T) {
	t.Parallel()

	const key = "a-test-request-key"

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	queue := runqueue.New(pool, 1, 1, time.Minute, time.Minute)
	accountID, reportID := uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(
		t.Context(),
		auth.Principal{AccountID: accountID, Role: "editor"},
	)
	_, err := pool.Exec(
		ctx,
		"insert into accounts (id,login,role,source) values ($1,'editor','editor','local')",
		accountID,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"insert into reports (id,name,dsl) values ($1,'report','{}')",
		reportID,
	)
	require.NoError(t, err)

	request := runqueue.RunRequest{
		ReportID:       reportID,
		Mode:           "test",
		ReportRevision: 1,
		ExportNodes:    []string{"second", "first"},
		Params: map[string]json.RawMessage{
			"label": json.RawMessage(`"\u0061"`),
			"limit": json.RawMessage(`9223372036854775807`),
		},
	}
	same := request

	same.Destination = new("file")
	same.ExportNodes = []string{"first", "second"}
	same.Params = map[string]json.RawMessage{
		"limit": json.RawMessage(`9223372036854775807`),
		"label": json.RawMessage(`"a"`),
	}

	approve := func(ctx context.Context, tx *sqlcgen.Queries) error {
		if authErr := auth.CheckMutationPermission(
			ctx,
			tx,
			auth.PermReportsWrite,
		); authErr != nil {
			return authErr
		}

		_, reportErr := tx.GetReportRowByID(
			ctx,
			pgtype.UUID{Bytes: reportID, Valid: true},
		)

		return reportErr
	}

	var calls atomic.Int32

	errRevision := errors.New("report revision changed")
	accept := func(ctx context.Context, tx *sqlcgen.Queries, request runqueue.RunRequest) (uuid.UUID, error) {
		calls.Add(1)

		row, reportErr := tx.GetReportRowByID(
			ctx,
			pgtype.UUID{Bytes: request.ReportID, Valid: true},
		)
		if reportErr != nil {
			return uuid.Nil, reportErr
		}

		if row.Revision != request.ReportRevision {
			return uuid.Nil, errRevision
		}

		return queue.Enqueue(ctx, tx, sqlcgen.Run{
			Kind: request.Mode, ReportID: row.ID, ReportRevision: &row.Revision,
			AuthorID: pgtype.UUID{Bytes: accountID, Valid: true},
		})
	}

	id, err := queue.AcceptIdempotent(
		ctx,
		accountID,
		"",
		request,
		approve,
		accept,
	)
	require.ErrorIs(t, err, runqueue.ErrInvalidIdempotencyKey)
	require.Equal(t, uuid.Nil, id)
	require.Zero(t, calls.Load())

	originalID := acceptSameRequestConcurrently(
		ctx,
		t,
		queue,
		accountID,
		key,
		request,
		same,
		approve,
		accept,
	)
	require.NotEqual(t, uuid.Nil, originalID)
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, []string{"second", "first"}, request.ExportNodes)

	var originalTime time.Time

	err = pool.QueryRow(ctx, `update idempotency_keys set created_at = statement_timestamp() - interval '23 hours' returning created_at`).
		Scan(&originalTime)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update reports set revision = 2 where id = $1",
		reportID,
	)
	require.NoError(t, err)

	id, err = queue.AcceptIdempotent(ctx, accountID, key, same, approve, accept)
	require.NoError(t, err)
	require.Equal(t, originalID, id)
	require.EqualValues(t, 1, calls.Load())

	var replayTime time.Time

	err = pool.QueryRow(ctx, "select created_at from idempotency_keys").
		Scan(&replayTime)
	require.NoError(t, err)
	require.Equal(t, originalTime, replayTime)

	changed := same

	changed.ExportNodes = []string{"first", "second", "second"}
	id, err = queue.AcceptIdempotent(
		ctx,
		accountID,
		key,
		changed,
		approve,
		accept,
	)
	require.ErrorIs(t, err, runqueue.ErrIdempotencyConflict)
	require.Equal(t, uuid.Nil, id)
	require.EqualValues(t, 1, calls.Load())

	_, err = pool.Exec(
		ctx,
		"update accounts set role = 'viewer' where id = $1",
		accountID,
	)
	require.NoError(t, err)

	id, err = queue.AcceptIdempotent(ctx, accountID, key, same, approve, accept)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
	require.Equal(t, uuid.Nil, id)
	require.EqualValues(t, 1, calls.Load())

	_, err = pool.Exec(
		ctx,
		"update accounts set role = 'editor' where id = $1",
		accountID,
	)
	require.NoError(t, err)

	var expiredAt time.Time

	err = pool.QueryRow(ctx, `update idempotency_keys set created_at = statement_timestamp() - interval '24 hours' returning created_at`).
		Scan(&expiredAt)
	require.NoError(t, err)

	id, err = queue.AcceptIdempotent(ctx, accountID, key, same, approve, accept)
	require.ErrorIs(t, err, errRevision)
	require.Equal(t, uuid.Nil, id)

	var expiredID uuid.UUID

	err = pool.QueryRow(ctx, "select run_id, created_at from idempotency_keys").
		Scan(&expiredID, &replayTime)
	require.NoError(t, err)
	require.Equal(t, originalID, expiredID)
	require.Equal(t, expiredAt, replayTime)

	_, err = pool.Exec(
		ctx,
		"update runs set state = 'succeeded' where id = $1",
		originalID,
	)
	require.NoError(t, err)

	changed.ReportRevision = 2
	changed.ExportNodes = nil

	errAudit := errors.New("cannot write accepted run audit")

	id, err = queue.AcceptIdempotent(
		ctx,
		accountID,
		key,
		changed,
		approve,
		func(ctx context.Context, tx *sqlcgen.Queries, normalized runqueue.RunRequest) (uuid.UUID, error) {
			enqueued, acceptErr := accept(ctx, tx, normalized)
			if acceptErr != nil {
				return uuid.Nil, acceptErr
			}

			return enqueued, errAudit
		},
	)
	require.ErrorIs(t, err, errAudit)
	require.Equal(t, uuid.Nil, id)

	err = pool.QueryRow(ctx, "select run_id, created_at from idempotency_keys").
		Scan(&expiredID, &replayTime)
	require.NoError(t, err)
	require.Equal(t, originalID, expiredID)
	require.Equal(t, expiredAt, replayTime)

	newID, err := queue.AcceptIdempotent(
		ctx,
		accountID,
		key,
		changed,
		approve,
		accept,
	)
	require.NoError(t, err)
	require.NotEqual(t, originalID, newID)

	var runs, keys int

	err = pool.QueryRow(ctx, "select (select count(*) from runs), (select count(*) from idempotency_keys)").
		Scan(&runs, &keys)
	require.NoError(t, err)
	require.Equal(t, 2, runs)
	require.Equal(t, 1, keys)
}

func acceptSameRequestConcurrently(
	ctx context.Context,
	t *testing.T,
	queue *runqueue.Queue,
	accountID uuid.UUID,
	key string,
	first, second runqueue.RunRequest,
	approve func(context.Context, *sqlcgen.Queries) error,
	accept func(context.Context, *sqlcgen.Queries, runqueue.RunRequest) (uuid.UUID, error),
) uuid.UUID {
	t.Helper()

	poolDeadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	approved := make(chan struct{}, 2)
	entered := make(chan struct{}, 2)
	release := make(chan struct{})

	type result struct {
		id  uuid.UUID
		err error
	}

	results := make(chan result, 2)
	for _, request := range []runqueue.RunRequest{first, second} {
		go func() {
			id, err := queue.AcceptIdempotent(
				poolDeadline,
				accountID,
				key,
				request,
				func(ctx context.Context, tx *sqlcgen.Queries) error {
					defer func() { approved <- struct{}{} }()

					return approve(ctx, tx)
				},
				func(ctx context.Context, tx *sqlcgen.Queries, normalized runqueue.RunRequest) (uuid.UUID, error) {
					if normalized.Destination == nil ||
						*normalized.Destination != "file" {
						return uuid.Nil, errors.New(
							"test destination was not normalized",
						)
					}

					entered <- struct{}{}

					select {
					case <-release:
						return accept(ctx, tx, normalized)
					case <-ctx.Done():
						return uuid.Nil, ctx.Err()
					}
				},
			)
			results <- result{id, err}
		}()
	}

	for _, done := range []<-chan struct{}{approved, approved, entered} {
		select {
		case <-done:
		case <-poolDeadline.Done():
			t.Fatal("concurrent requests did not reach transaction checks")
		}
	}

	close(release)

	accepted, replayed := <-results, <-results
	require.NoError(t, accepted.err)
	require.NoError(t, replayed.err)
	require.Equal(t, accepted.id, replayed.id)

	return accepted.id
}

func TestValidateIdempotencyKey(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"", strings.Repeat("a", 15), strings.Repeat("a", 129), "a-test-key-with-☀", "a-test-key-with-\x00", "a-test-key-with-\t"} {
		require.ErrorIs(
			t,
			runqueue.ValidateIdempotencyKey(key),
			runqueue.ErrInvalidIdempotencyKey,
		)
	}

	require.NoError(t, runqueue.ValidateIdempotencyKey(strings.Repeat("a", 16)))
	require.NoError(
		t,
		runqueue.ValidateIdempotencyKey(strings.Repeat("a", 128)),
	)
}
