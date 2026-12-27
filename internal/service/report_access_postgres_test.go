package service

import (
	"context"
	"log/slog"
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportAccess(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	writer := NewReportWriter(pool, slog.New(slog.DiscardHandler))

	account := func(role string) context.Context {
		t.Helper()

		id := uuid.New()
		_, err := pool.Exec(t.Context(), `
			insert into accounts (id, login, display_name, source, role, password_hash)
			values ($1, $2, $2, 'local', $2, 'unused')
		`, id, role)
		require.NoError(t, err)

		ctx := auth.WithPrincipal(t.Context(), auth.Principal{
			AccountID:   id,
			Role:        role,
			Permissions: []string{string(auth.PermPublishReports)},
		})

		return audit.WithActor(
			ctx,
			audit.Actor{ID: id, Login: role, Method: audit.MethodToken},
		)
	}

	admin, editor := account(auth.RoleAdmin), account(auth.RoleEditor)
	group := uuid.New()
	_, err := pool.Exec(
		admin,
		"insert into access_groups (id, name, name_norm) values ($1, 'Ops', 'ops')",
		group,
	)
	require.NoError(t, err)

	input := ReportInput{DSL: writeValidationDSL(httpReportSource, "")}
	row, err := writer.Create(editor, input)
	require.NoError(t, err)

	id := uuid.UUID(row.ID.Bytes)

	reader := NewReportReader(pool)
	access, err := reader.GetAccess(editor, id)
	require.NoError(t, err)
	require.Equal(t, access.OwnerID, *access.CreatorID)
	require.Empty(t, access.GroupIDs)

	_, err = pool.Exec(
		admin,
		"insert into report_alert_groups values ($1,$2)",
		id,
		group,
	)
	require.NoError(t, err)

	inputACL := access.ObjectAssignments

	inputACL.Everyone = objectRights(1)
	inputACL.GroupIDs = []uuid.UUID{group}
	inputACL.Groups = objectRights(2)
	require.ErrorIs(
		t,
		writer.SetAccess(editor, id, row.Revision, inputACL),
		auth.ErrPermissionDenied,
	)

	inputACL.Everyone = objectRights(0)
	inputACL.GroupIDs = []uuid.UUID{group, group}
	require.ErrorAs(
		t,
		writer.SetAccess(editor, id, row.Revision, inputACL),
		new(*auth.ValidationError),
	)

	inputACL.GroupIDs = []uuid.UUID{}
	inputACL.Everyone = objectRights(1)
	require.NoError(t, writer.SetAccess(admin, id, row.Revision, inputACL))

	inputACL.GroupIDs = []uuid.UUID{group}
	require.NoError(t, writer.SetAccess(editor, id, row.Revision+1, inputACL))

	updated, err := reader.GetAccess(editor, id)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{group}, updated.GroupIDs)
	require.Equal(t, row.Revision+2, updated.Revision)

	_, err = writer.Update(editor, id, row.Revision, input)
	require.ErrorAs(t, err, new(*models.VersionConflictError))

	inputACL.Everyone = objectRights(3)
	require.ErrorIs(
		t,
		writer.SetAccess(editor, id, updated.Revision, inputACL),
		auth.ErrPermissionDenied,
	)

	other := localAccountContext(t, pool, auth.RoleEditor)
	principal, _ := auth.PrincipalFrom(other)

	_, err = reader.GetAccess(other, id)
	require.ErrorIs(t, err, models.ErrNotFound)

	_, err = writer.Copy(other, id, updated.Revision, "Private", nil, nil)
	require.ErrorIs(t, err, models.ErrNotFound)

	inputACL.Everyone = objectRights(0)
	inputACL.GroupIDs = []uuid.UUID{}
	inputACL.OwnerID = principal.AccountID
	require.NoError(t, writer.SetAccess(editor, id, updated.Revision, inputACL))

	_, err = reader.GetAccess(editor, id)
	require.ErrorIs(t, err, models.ErrNotFound)

	closed, err := reader.Get(other, principal, id)
	require.NoError(t, err)
	require.False(t, closed.AllAccess)
	require.Empty(t, closed.Groups)

	var alertGroup uuid.UUID

	require.NoError(
		t,
		pool.QueryRow(admin, "select group_id from report_alert_groups where report_id=$1", id).
			Scan(&alertGroup),
	)
	require.Equal(t, group, alertGroup)

	require.Equal(t, row.Version, closed.Version)

	archived, err := writer.Archive(other, id, closed.Revision)
	require.NoError(t, err)
	require.ErrorIs(
		t,
		writer.SetAccess(admin, id, archived.Revision, inputACL),
		ErrReportArchived,
	)

	var auditCount int

	err = pool.QueryRow(admin, "select count(*) from audit_events where action = 'report.access' and result = 'success'").
		Scan(&auditCount)
	require.NoError(t, err)
	require.Equal(t, 3, auditCount)
}
