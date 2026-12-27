package service

import (
	"context"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/db/sqlcgen"
	"prism/internal/dsl"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

type testReportLifecycleRuns struct {
	canceled   pgtype.UUID
	unfinished bool
}

func (r *testReportLifecycleRuns) CancelPending(
	_ context.Context,
	_ *sqlcgen.Queries,
	id pgtype.UUID,
) error {
	r.canceled = id

	return nil
}

func (r *testReportLifecycleRuns) HasUnfinished(
	context.Context,
	*sqlcgen.Queries,
	pgtype.UUID,
) (bool, error) {
	return r.unfinished, nil
}

func TestPostgresReportLifecycle(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	accountID, groupID := uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{
		AccountID: accountID, Role: auth.RoleAdmin,
	})

	ctx = audit.WithActor(ctx, audit.Actor{
		ID: accountID, Login: "admin", Method: audit.MethodSession,
	})

	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'lifecycle', 'Admin', 'local', 'admin', 'unused')
	`, accountID)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"insert into access_groups (id, name, name_norm) values ($1, 'Ops', 'ops')",
		groupID,
	)
	require.NoError(t, err)

	insertCron := func() {
		t.Helper()

		_, insertErr := pool.Exec(ctx, `
			insert into crons (name, cron, public_id) values ('daily', '0 9 * * *', $1)
		`, uuid.New())
		require.NoError(t, insertErr)
	}
	insertCron()

	writer := NewReportWriter(pool, nil)
	runs := &testReportLifecycleRuns{}

	writer.runs = runs

	created, err := writer.Create(ctx, ReportInput{
		DSL: writeValidationDSL(httpReportSource, ""),
	})
	require.NoError(t, err)

	id := uuid.UUID(created.ID.Bytes)

	active, err := writer.Update(ctx, id, created.Revision, ReportInput{
		DSL: writeValidationDSL(
			httpReportSource,
			`"active":true,"crons":["daily"],"x-ui":{"number": 9007199254740993, "nul":"\u0000"},`,
		),
	})
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update reports set everyone_mask = 3 where id = $1",
		id,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"insert into report_access_groups values ($1, $2)",
		id,
		groupID,
	)
	require.NoError(t, err)

	_, err = writer.Delete(ctx, id, active.Revision, true)
	require.ErrorIs(t, err, ErrReportNotArchived)

	link := uuid.New()

	var expiresAt pgtype.Timestamptz

	err = pool.QueryRow(ctx, `
		insert into public_links (id, report_id, token_hash, expires_at)
		values ($1, $2, decode(repeat('ab', 32), 'hex'), now() + interval '1 day')
		returning expires_at
	`, link, id).Scan(&expiresAt)
	require.NoError(t, err)

	assertLinkRevoked := func() pgtype.Timestamptz {
		t.Helper()

		var (
			revokedAt, expiry pgtype.Timestamptz
			reason            string
			reportID          uuid.UUID
		)

		scanErr := pool.QueryRow(ctx, `
			select report_id, revoked_at, revoke_reason, expires_at from public_links where id = $1
		`, link).Scan(&reportID, &revokedAt, &reason, &expiry)
		require.NoError(t, scanErr)
		require.Equal(t, id, reportID)
		require.True(t, revokedAt.Valid)
		require.Equal(t, "report_archived", reason)
		require.Equal(t, expiresAt, expiry)

		return revokedAt
	}

	copied, err := writer.Copy(ctx, id, active.Revision, "copy", nil, nil)
	require.NoError(t, err)
	require.False(t, copied.Active)
	require.False(t, copied.Archived)
	require.False(t, copied.AllAccess)
	require.Empty(t, copied.Groups)
	require.EqualValues(t, 1, copied.Version)

	copyDef, err := dsl.Parse(copied.Dsl)
	require.NoError(t, err)
	require.False(t, copyDef.Active)
	require.Equal(t, "copy", copyDef.Name)
	require.Contains(t, string(copied.Dsl), `"number": 9007199254740993, "nul"`)
	require.Contains(t, string(copyDef.XUI), `\u0000`)
	require.Equal(t, []string{"daily"}, copyDef.Crons)

	archived, err := writer.Archive(ctx, id, active.Revision)
	require.NoError(t, err)
	require.False(t, archived.Active)
	require.True(t, archived.Archived)
	require.Equal(t, id, uuid.UUID(runs.canceled.Bytes))
	require.Equal(t, active.Revision+1, archived.Revision)
	require.Equal(t, active.Version+1, archived.Version)

	archivedDef, err := dsl.Parse(archived.Dsl)
	require.NoError(t, err)
	require.False(t, archivedDef.Active)
	require.JSONEq(t, string(copyDef.XUI), string(archivedDef.XUI))

	revokedAt := assertLinkRevoked()

	_, err = writer.Update(ctx, id, archived.Revision, ReportInput{})
	require.ErrorIs(t, err, ErrReportArchived)

	fromArchive, err := writer.Copy(
		ctx,
		id,
		archived.Revision,
		"from_archive",
		nil, nil,
	)
	require.NoError(t, err)
	require.False(t, fromArchive.Archived)
	require.EqualValues(t, 1, fromArchive.Version)

	_, err = pool.Exec(ctx, "delete from crons where name = 'daily'")
	require.NoError(t, err)

	_, err = writer.Restore(ctx, id, archived.Revision)
	require.ErrorAs(t, err, new(*ReportValidationError))

	insertCron()

	// В прежних данных выключенный отчёт мог хранить active=true в DSL.
	injectStaleDSL := func() {
		t.Helper()

		_, updateErr := pool.Exec(
			ctx,
			"update reports set dsl=$2 where id=$1",
			id,
			active.Dsl,
		)
		require.NoError(t, updateErr)
	}
	assertInactive := func() {
		t.Helper()

		var raw []byte

		require.NoError(
			t,
			pool.QueryRow(ctx, "select dsl from reports where id=$1", id).
				Scan(&raw),
		)
		require.Equal(t, archived.Dsl, raw)
	}

	injectStaleDSL()

	restored, err := writer.Restore(ctx, id, archived.Revision)
	require.NoError(t, err)
	require.Equal(t, archived.Revision+1, restored.Revision)
	require.Equal(t, archived.Version, restored.Version)
	require.False(t, restored.Active)
	require.False(t, restored.Archived)
	require.False(t, restored.ViewerVisible)
	require.True(t, restored.AllAccess)
	require.Len(t, restored.Groups, 1)
	require.Equal(t, groupID, uuid.UUID(restored.Groups[0].Bytes))

	require.Equal(t, revokedAt, assertLinkRevoked())

	assertInactive()
	injectStaleDSL()

	archivedAgain, err := writer.Archive(ctx, id, restored.Revision)
	require.NoError(t, err)
	require.Equal(t, restored.Version, archivedAgain.Version)
	assertInactive()

	runs.unfinished = true

	_, err = writer.Delete(ctx, id, archivedAgain.Revision, true)
	require.ErrorIs(t, err, ErrReportRunInProgress)

	runs.unfinished = false

	_, err = writer.Delete(ctx, id, archivedAgain.Revision, true)
	require.NoError(t, err)

	require.Equal(t, revokedAt, assertLinkRevoked())

	reusedName, err := setReportField(created.Dsl, "name", "REPORT")
	require.NoError(t, err)

	_, err = writer.Create(ctx, ReportInput{DSL: reusedName})
	require.ErrorIs(t, err, models.ErrAlreadyExist)
}
