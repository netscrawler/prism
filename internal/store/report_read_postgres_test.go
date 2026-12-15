package store

import (
	"testing"

	"support_bot/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresLKReportAccess(t *testing.T) {
	t.Parallel()

	pool := postgresReportPool(t)
	ctx := t.Context()
	q := sqlcgen.New(pool)
	exec := func(statement string, args ...any) {
		t.Helper()

		_, err := pool.Exec(ctx, statement, args...)
		require.NoError(t, err)
	}

	account := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	member := pgtype.UUID{
		Bytes: uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		Valid: true,
	}
	foreign := pgtype.UUID{
		Bytes: uuid.MustParse("00000000-0000-0000-0000-000000000002"),
		Valid: true,
	}
	publicID, memberID, foreignID, inactiveID, archivedID :=
		uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()

	exec(
		"insert into accounts(id, login, source, role) values ($1, 'reader', 'local', 'viewer')",
		account,
	)
	exec(
		"insert into access_groups(id, name, name_norm) values ($1, 'Member', 'member'), ($2, 'Foreign', 'foreign')",
		member,
		foreign,
	)
	exec(
		"insert into account_groups(account_id, group_id) values ($1, $2)",
		account,
		member,
	)
	exec(
		`insert into reports(id, name, dsl, active, archived, all_access) values
	    ($1, 'a-public', '{"title":"Public"}', true, false, true),
	    ($2, 'b-member', '{"title":"Rate 100%","uses_period":false,"x-ui":{"note":"\u0000","number":1e200000},"nodes":[{"component":"src.http","properties":{"secret":"token"}}]}', true, false, false),
	    ($3, 'c-foreign', '{"title":"Foreign"}', true, false, false),
	    ($4, 'd-inactive', '{"title":"Inactive"}', false, false, true),
	    ($5, 'e-archived', '{"title":"Archived"}', true, true, true)`,
		publicID,
		memberID,
		foreignID,
		inactiveID,
		archivedID,
	)
	exec(`insert into report_access_groups(report_id, group_id) values
	    ($1, $3), ($1, $2), ($4, $3)`, memberID, member, foreign, foreignID)
	exec(
		`insert into runs(id, report_id, report_name, kind, state, created_at, started_at, finished_at) values
	    ($1, $3, 'a-public', 'cron', 'failed', now() - interval '1 minute', now(), now()),
	    ($2, $3, 'a-public', 'test', 'succeeded', now(), now(), now())`,
		uuid.New(),
		uuid.New(),
		publicID,
	)

	rows, err := q.ListLKReports(
		ctx,
		sqlcgen.ListLKReportsParams{AccountID: account, Limit: 5},
	)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "a-public", rows[0].Name)
	require.True(t, rows[0].UsesPeriod)
	require.Empty(t, rows[0].LastRunStatus)
	require.Equal(t, "b-member", rows[1].Name)
	require.False(t, rows[1].UsesPeriod)
	require.Empty(t, rows[1].Groups)

	count, err := q.CountLKReports(
		ctx,
		sqlcgen.CountLKReportsParams{AccountID: account},
	)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)

	for _, filter := range []struct {
		groupID    pgtype.UUID
		privileged bool
		want       int
	}{
		{groupID: foreign},
		{groupID: pgtype.UUID{Bytes: uuid.New(), Valid: true}},
		{groupID: member, want: 1},
		{groupID: foreign, privileged: true, want: 2},
	} {
		filteredCount, countErr := q.CountLKReports(
			ctx,
			sqlcgen.CountLKReportsParams{
				Privileged: filter.privileged,
				AccountID:  account,
				GroupID:    filter.groupID,
			},
		)
		require.NoError(t, countErr)
		require.EqualValues(
			t,
			filter.want,
			filteredCount,
			"group %v",
			filter.groupID,
		)

		filteredRows, listErr := q.ListLKReports(
			ctx,
			sqlcgen.ListLKReportsParams{
				Privileged: filter.privileged,
				AccountID:  account,
				GroupID:    filter.groupID,
				Limit:      5,
			},
		)
		require.NoError(t, listErr)
		require.Len(t, filteredRows, filter.want, "group %v", filter.groupID)
	}

	rows, err = q.ListLKReports(
		ctx,
		sqlcgen.ListLKReportsParams{Privileged: true, Limit: 5},
	)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Equal(t, "succeeded", rows[0].LastRunStatus)
	require.Empty(t, rows[1].LastRunStatus)
	require.Equal(t, []pgtype.UUID{member, foreign}, rows[1].Groups)

	rows, err = q.ListLKReports(ctx, sqlcgen.ListLKReportsParams{
		Privileged: true,
		Limit:      5,
		Q:          "RATE 100%",
		GroupID:    member,
		Active:     new(true),
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "b-member", rows[0].Name)

	rows, err = q.ListLKReports(
		ctx,
		sqlcgen.ListLKReportsParams{Privileged: true, Limit: 5, Q: "_"},
	)
	require.NoError(t, err)
	require.Empty(t, rows)

	for _, id := range []uuid.UUID{foreignID, inactiveID, archivedID} {
		row, getErr := q.GetLKReport(ctx, sqlcgen.GetLKReportParams{
			AccountID: account,
			ID:        pgtype.UUID{Bytes: id, Valid: true},
		})
		require.NoError(t, getErr)
		require.False(t, row.ViewerVisible)
	}

	require.NoError(t, ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		if bumpErr := tx.BumpReportsRevisionForGroup(
			ctx,
			member,
		); bumpErr != nil {
			return bumpErr
		}

		_, deleteErr := tx.DeleteAccessGroup(ctx, member)

		return deleteErr
	}))

	row, err := q.GetLKReport(ctx, sqlcgen.GetLKReportParams{
		Privileged: true,
		AccountID:  account,
		ID:         pgtype.UUID{Bytes: memberID, Valid: true},
	})
	require.NoError(t, err)
	require.False(t, row.ViewerVisible)
	require.Equal(t, []pgtype.UUID{foreign}, row.Groups)
	require.EqualValues(t, 2, row.Revision)
	require.Contains(
		t,
		string(row.Dsl),
		`"x-ui":{"note":"\u0000","number":1e200000}`,
	)

	usages, err := q.ListSecretUsage(ctx, []string{"token"})
	require.NoError(t, err)
	require.Len(t, usages, 1)
	require.Equal(t, memberID, uuid.UUID(usages[0].ID.Bytes))
}
