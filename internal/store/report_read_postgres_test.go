package store

import (
	"testing"

	"prism/internal/db"
	"prism/internal/db/sqlcgen"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportAccess(t *testing.T) {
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
	admin := pgtype.UUID{Bytes: uuid.New(), Valid: true}
	exec(
		"insert into accounts(id,login,source,role)values($1,'admin','local','admin')",
		admin,
	)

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
		`insert into reports(id, name, dsl, active, archived, everyone_mask) values
	    ($1, 'a-public', '{"title":"Public"}', true, false, 3),
	    ($2, 'b-member', '{"title":"Rate 100%","uses_period":false,"x-ui":{"note":"\u0000","number":1e200000},"nodes":[{"component":"src.http","properties":{"secret":"token"}}]}', true, false, 0),
	    ($3, 'c-foreign', '{"title":"Foreign"}', true, false, 0),
	    ($4, 'd-inactive', '{"title":"Inactive"}', false, false, 3),
	    ($5, 'e-archived', '{"title":"Archived"}', true, true, 3)`,
		publicID,
		memberID,
		foreignID,
		inactiveID,
		archivedID,
	)
	exec("update reports set group_mask=3")
	exec(`insert into report_access_groups(report_id, group_id) values
	    ($1, $3), ($1, $2), ($4, $3), ($5, $3), ($6, $2)`,
		memberID, member, foreign, foreignID, publicID, inactiveID)
	exec(
		`insert into runs(id, report_id, report_name, kind, state, created_at, started_at, finished_at) values
	    ($1, $3, 'a-public', 'cron', 'failed', now() - interval '1 minute', now(), now()),
	    ($2, $3, 'a-public', 'test', 'succeeded', now(), now(), now())`,
		uuid.New(),
		uuid.New(),
		publicID,
	)

	rows, err := q.ListReports(
		ctx,
		sqlcgen.ListReportsParams{AccountID: account, Limit: 5},
	)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, "a-public", rows[0].Name)
	require.True(t, rows[0].UsesPeriod)
	require.Empty(t, rows[0].LastRunStatus)
	require.Equal(t, "b-member", rows[1].Name)
	require.False(t, rows[1].UsesPeriod)
	require.Empty(t, rows[1].Groups)
	require.Equal(t, []string{"Member"}, rows[1].GroupNames)
	require.True(t, rows[1].GroupsPartial)

	count, err := q.CountReports(
		ctx,
		sqlcgen.CountReportsParams{AccountID: account},
	)
	require.NoError(t, err)
	require.EqualValues(t, 2, count)

	for _, filter := range []struct {
		groupIDs   []pgtype.UUID
		privileged bool
		want       int
	}{
		{groupIDs: []pgtype.UUID{foreign}},
		{groupIDs: []pgtype.UUID{{Bytes: uuid.New(), Valid: true}}},
		{groupIDs: []pgtype.UUID{member}, want: 1},
		{groupIDs: []pgtype.UUID{member, foreign}, want: 1},
		{groupIDs: []pgtype.UUID{foreign}, privileged: true, want: 3},
		{groupIDs: []pgtype.UUID{member, member}, privileged: true, want: 2},
		{groupIDs: []pgtype.UUID{member, foreign}, privileged: true, want: 4},
	} {
		reader := account
		if filter.privileged {
			reader = admin
		}

		filteredCount, countErr := q.CountReports(
			ctx,
			sqlcgen.CountReportsParams{
				Privileged: filter.privileged,
				AccountID:  reader,
				GroupIds:   filter.groupIDs,
			},
		)
		require.NoError(t, countErr)
		require.EqualValues(
			t,
			filter.want,
			filteredCount,
			"group %v",
			filter.groupIDs,
		)

		filteredRows, listErr := q.ListReports(
			ctx,
			sqlcgen.ListReportsParams{
				Privileged: filter.privileged,
				AccountID:  reader,
				GroupIds:   filter.groupIDs,
				Limit:      5,
			},
		)
		require.NoError(t, listErr)
		require.Len(t, filteredRows, filter.want, "group %v", filter.groupIDs)
	}

	rows, err = q.ListReports(
		ctx,
		sqlcgen.ListReportsParams{AccountID: admin, Privileged: true, Limit: 5},
	)
	require.NoError(t, err)
	require.Len(t, rows, 4)
	require.Equal(t, "succeeded", rows[0].LastRunStatus)
	require.Empty(t, rows[1].LastRunStatus)
	require.Equal(t, []pgtype.UUID{member, foreign}, rows[1].Groups)

	rows, err = q.ListReports(ctx, sqlcgen.ListReportsParams{
		AccountID:  admin,
		Privileged: true,
		GroupIds:   []pgtype.UUID{member, foreign},
		Offset:     2,
		Limit:      1,
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "c-foreign", rows[0].Name)

	rows, err = q.ListReports(ctx, sqlcgen.ListReportsParams{
		AccountID:  admin,
		Privileged: true,
		Limit:      5,
		Q:          "RATE 100%",
		GroupIds:   []pgtype.UUID{member, foreign},
		Active:     new(true),
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "b-member", rows[0].Name)

	rows, err = q.ListReports(
		ctx,
		sqlcgen.ListReportsParams{
			AccountID:  admin,
			Privileged: true,
			Limit:      5,
			Q:          "_",
		},
	)
	require.NoError(t, err)
	require.Empty(t, rows)

	for _, id := range []uuid.UUID{foreignID, inactiveID, archivedID} {
		row, getErr := q.GetReport(ctx, sqlcgen.GetReportParams{
			AccountID: account,
			ID:        pgtype.UUID{Bytes: id, Valid: true},
		})
		require.NoError(t, getErr)
		require.False(t, row.ViewerVisible)
	}

	require.NoError(t, db.ExecTx(ctx, pool, func(tx *sqlcgen.Queries) error {
		if bumpErr := tx.BumpReportsRevisionForGroup(
			ctx,
			member,
		); bumpErr != nil {
			return bumpErr
		}

		_, deleteErr := tx.DeleteAccessGroup(ctx, member)

		return deleteErr
	}))

	row, err := q.GetReport(ctx, sqlcgen.GetReportParams{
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

	usages, err := q.ListSecretUsage(
		ctx,
		sqlcgen.ListSecretUsageParams{SecretNames: []string{"token"}},
	)
	require.NoError(t, err)
	require.Len(t, usages, 1)
	require.Equal(t, memberID, uuid.UUID(usages[0].ID.Bytes))
}
