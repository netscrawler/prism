package service

import (
	"context"
	"log/slog"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/dsl"
	"support_bot/internal/models"
	"support_bot/internal/store"
	"support_bot/internal/testpostgres"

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

	writer := NewReportWriter(pool, nil, nil)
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
			`"active":true,"crons":["daily"],"x-ui":{"number":9007199254740993,"nul":"\u0000"},`,
		),
	})
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update reports set all_access = true where id = $1",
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

	reports := store.NewReportStore(pool, slog.New(slog.DiscardHandler))
	link, err := reports.CreatePublicLink(ctx, active.Name, 0)
	require.NoError(t, err)

	_, err = reports.GetByPublicID(ctx, link)
	require.NoError(t, err)

	expired, err := reports.CreatePublicLink(ctx, active.Name, 0)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		"update public_reports set expires_at = now() - interval '1 minute' where public_id = $1",
		expired,
	)
	require.NoError(t, err)

	_, err = reports.GetByPublicID(ctx, expired)
	require.ErrorIs(t, err, models.ErrLinkExpired)

	copied, err := writer.Copy(ctx, id, active.Revision, "copy", nil)
	require.NoError(t, err)
	require.False(t, copied.Archived)
	require.False(t, copied.AllAccess)
	require.Empty(t, copied.Groups)
	require.EqualValues(t, 1, copied.Version)

	copyDef, err := dsl.Parse(copied.Dsl)
	require.NoError(t, err)
	require.False(t, copyDef.Active)
	require.Equal(t, "copy", copyDef.Name)
	require.Contains(t, string(copyDef.XUI), "9007199254740993")
	require.Contains(t, string(copyDef.XUI), `\u0000`)
	require.Equal(t, []string{"daily"}, copyDef.Crons)

	archived, err := writer.Archive(ctx, id, active.Revision)
	require.NoError(t, err)
	require.True(t, archived.Archived)
	require.Equal(t, id, uuid.UUID(runs.canceled.Bytes))
	require.Equal(t, active.Revision+1, archived.Revision)
	require.Equal(t, active.Version+1, archived.Version)

	archivedDef, err := dsl.Parse(archived.Dsl)
	require.NoError(t, err)
	require.False(t, archivedDef.Active)
	require.JSONEq(t, string(copyDef.XUI), string(archivedDef.XUI))

	_, err = reports.GetByPublicID(ctx, link)
	require.ErrorIs(t, err, models.ErrLinkExpired)

	_, err = reports.CreatePublicLink(ctx, archivedDef.Name, 0)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = writer.Update(ctx, id, archived.Revision, ReportInput{})
	require.ErrorIs(t, err, ErrReportArchived)

	fromArchive, err := writer.Copy(
		ctx,
		id,
		archived.Revision,
		"from_archive",
		nil,
	)
	require.NoError(t, err)
	require.False(t, fromArchive.Archived)
	require.EqualValues(t, 1, fromArchive.Version)

	_, err = pool.Exec(ctx, "delete from crons where name = 'daily'")
	require.NoError(t, err)

	_, err = writer.Restore(ctx, id, archived.Revision)
	require.ErrorAs(t, err, new(*ReportValidationError))

	insertCron()

	restored, err := writer.Restore(ctx, id, archived.Revision)
	require.NoError(t, err)
	require.Equal(t, archived.Revision+1, restored.Revision)
	require.Equal(t, archived.Version, restored.Version)
	require.False(t, restored.Archived)
	require.False(t, restored.ViewerVisible)
	require.True(t, restored.AllAccess)
	require.Len(t, restored.Groups, 1)
	require.Equal(t, groupID, uuid.UUID(restored.Groups[0].Bytes))

	_, err = reports.GetByPublicID(ctx, link)
	require.ErrorIs(t, err, models.ErrLinkExpired)

	archivedAgain, err := writer.Archive(ctx, id, restored.Revision)
	require.NoError(t, err)
	require.Equal(t, restored.Version, archivedAgain.Version)

	runs.unfinished = true

	_, err = writer.Delete(ctx, id, archivedAgain.Revision, true)
	require.ErrorIs(t, err, ErrReportRunInProgress)

	runs.unfinished = false

	_, err = writer.Delete(ctx, id, archivedAgain.Revision, true)
	require.NoError(t, err)

	_, err = reports.GetByPublicID(ctx, link)
	require.ErrorIs(t, err, models.ErrLinkExpired)

	reusedName, err := inactiveReportDSL(created.Dsl, new("REPORT"))
	require.NoError(t, err)

	_, err = writer.Create(ctx, ReportInput{DSL: reusedName})
	require.ErrorIs(t, err, models.ErrAlreadyExist)
}
