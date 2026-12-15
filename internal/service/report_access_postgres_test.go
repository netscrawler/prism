package service

import (
	"context"
	"log/slog"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
	"support_bot/internal/store"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresReportAccess(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	writer := NewReportWriter(pool, nil, slog.New(slog.DiscardHandler))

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

	_, err = writer.SetAccess(
		editor,
		id,
		row.Revision,
		true,
		[]uuid.UUID{group},
	)
	require.ErrorIs(t, err, auth.ErrPermissionDenied)

	_, err = writer.SetAccess(
		editor,
		id,
		row.Revision,
		false,
		[]uuid.UUID{group, group},
	)
	require.ErrorAs(t, err, new(*ReportValidationError))

	published, err := writer.SetAccess(admin, id, row.Revision, true, nil)
	require.NoError(t, err)
	require.True(t, published.AllAccess)
	require.Equal(t, row.Version, published.Version)

	updated, err := writer.SetAccess(
		editor,
		id,
		published.Revision,
		true,
		[]uuid.UUID{group},
	)
	require.NoError(t, err)
	require.True(t, updated.AllAccess)
	require.Len(t, updated.Groups, 1)
	require.Equal(t, group, uuid.UUID(updated.Groups[0].Bytes))
	require.Equal(t, published.Revision+1, updated.Revision)

	_, err = writer.Update(editor, id, published.Revision, input)
	require.ErrorAs(t, err, new(*store.VersionConflictError))

	closed, err := writer.SetAccess(editor, id, updated.Revision, false, nil)
	require.NoError(t, err)
	require.False(t, closed.AllAccess)
	require.Empty(t, closed.Groups)
	require.Equal(t, row.Version, closed.Version)

	archived, err := writer.Archive(editor, id, closed.Revision)
	require.NoError(t, err)

	_, err = writer.SetAccess(admin, id, archived.Revision, true, nil)
	require.ErrorIs(t, err, ErrReportArchived)

	var auditCount int

	err = pool.QueryRow(admin, "select count(*) from audit_events where action = 'report.access' and result = 'success'").
		Scan(&auditCount)
	require.NoError(t, err)
	require.Equal(t, 3, auditCount)
}
