package service

import (
	"context"
	"encoding/base64"
	"log/slog"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/secret"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresSecretWritesRequireAuditAndCurrentPermission(t *testing.T) {
	t.Parallel()

	const name = "billing"

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	id := uuid.New()
	_, err := pool.Exec(ctx, `
		insert into accounts (id, login, display_name, source, role, password_hash)
		values ($1, 'secretadmin', 'Admin', 'local', 'admin', 'unused')
	`, id)
	require.NoError(t, err)

	ctx = auth.WithPrincipal(ctx, auth.Principal{
		AccountID: id, Login: "secretadmin", Role: auth.RoleAdmin,
	})

	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	writer := NewSecretWriter(pool, key)

	_, err = writer.Create(ctx, name, "example.test", "plaintext")
	require.ErrorContains(t, err, "audit: no actor")

	var count int

	err = pool.QueryRow(ctx, "select count(*) from secrets where name = $1", name).
		Scan(&count)
	require.NoError(t, err)
	require.Zero(t, count)

	ctx = audit.WithActor(ctx, audit.Actor{
		ID: id, Login: "secretadmin", Method: audit.MethodToken,
	})

	_, err = NewSecretWriter(
		pool,
		nil,
	).Create(ctx, name, "example.test", "plaintext")
	require.ErrorIs(t, err, ErrSecretsKeyUnavailable)

	_, err = pool.Exec(
		ctx,
		"update accounts set role = 'viewer' where id = $1",
		id,
	)
	require.NoError(t, err)

	_, err = writer.Create(ctx, name, "example.test", "plaintext")
	require.ErrorIs(t, err, auth.ErrPermissionDenied)
}

func TestPostgresSecretDeleteWaitsForArchivedReportReference(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	admin, cancel := context.WithTimeout(
		localAccountContext(t, pool, auth.RoleAdmin),
		5*time.Second,
	)

	defer cancel()

	editor := localAccountContext(t, pool, auth.RoleEditor)
	log := slog.New(slog.DiscardHandler)
	input := ReportInput{
		DSL: writeValidationDSL(`{"id":"data","component":"src.http",
		"properties":{"card_uuid":"https://xn--bcher-kva.example/data","secret":"billing"}}`, ""),
	}

	_, err := NewReportWriter(pool, log).Create(editor, input)

	var invalid *ReportValidationError

	require.ErrorAs(t, err, &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(t, "secret_not_found", invalid.Result.Fields[0].Code)
	require.Equal(
		t,
		"/nodes/0/properties/secret",
		invalid.Result.Fields[0].Path,
	)

	key, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	writer := NewSecretWriter(pool, key)
	created, err := writer.Create(
		admin,
		"billing",
		" BÜCHER.example ",
		"private-value",
	)
	require.NoError(t, err)
	require.Equal(t, "bücher.example", created.Host)

	_, err = pool.Exec(
		admin,
		`update source_access set everyone_mask=2 where name='billing'`,
	)
	require.NoError(t, err)

	tx, err := pool.Begin(editor)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(editor) }()

	report, err := NewReportWriter(tx, log).Create(editor, input)
	require.NoError(t, err)

	_, err = tx.Exec(
		editor,
		"update reports set archived = true where id = $1",
		report.ID,
	)
	require.NoError(t, err)

	blocker := tx.Conn().PgConn().PID()
	id := uuid.UUID(created.ID.Bytes)
	done := make(chan error, 1)

	go func() { done <- writer.Delete(admin, id, created.Revision) }()

	require.Eventually(t, func() bool {
		var blocked bool

		queryErr := pool.QueryRow(admin, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
			and $1 = any(pg_blocking_pids(pid))
		)`, blocker).Scan(&blocked)

		return queryErr == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(editor))

	var inUse *SecretInUseError

	require.ErrorAs(t, <-done, &inUse)
	require.Len(t, inUse.Usage, 1)
	require.Equal(t, uuid.UUID(report.ID.Bytes), inUse.Usage[0].ReportID)
	require.True(t, inUse.Usage[0].Archived)

	updated, err := writer.Update(
		admin,
		id,
		created.Revision,
		"xn--bcher-kva.example",
		"new-value",
	)
	require.NoError(t, err)
	require.Equal(t, created.Revision+1, updated.Revision)
}
