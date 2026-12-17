package cli

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/processor/lua"
	"support_bot/internal/service"
	"support_bot/internal/store"
	"support_bot/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresCtlSecretAuditAndHostBinding(t *testing.T) {
	t.Parallel()

	const (
		name        = "billing"
		host        = "xn--bcher-kva.example"
		firstValue  = "private-first-value"
		secondValue = "private-second-value"
	)

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	writer := service.NewSecretWriter(pool, cipher)
	actor := ctlActor()
	ctx := audit.WithActor(t.Context(), actor)
	noKey := service.NewSecretWriter(pool, nil)
	require.ErrorIs(
		t,
		noKey.SetFromCtl(ctx, name, host, firstValue),
		service.ErrSecretsKeyUnavailable,
	)

	var invalid *service.SecretValidationError

	require.ErrorAs(t, writer.SetFromCtl(ctx, name, " ", firstValue), &invalid)
	require.Equal(t, "host", invalid.Field)
	require.NoError(
		t,
		writer.SetFromCtl(ctx, name, " BÜCHER.example ", firstValue),
	)

	secrets := store.NewSecretStore(pool, cipher)
	metadata, count, err := secrets.ListMetadata(ctx, "BILL", 1, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), count)
	require.Len(t, metadata, 1)
	require.Equal(t, int64(1), metadata[0].Revision)

	id := uuid.New()

	_, err = pool.Exec(ctx, `
		insert into reports (id, name, archived, dsl) values ($1, 'Orders', true, '{
		  "nodes":[{"id":"data","component":"src.http","properties":{
		    "card_uuid":"https://xn--bcher-kva.example/path","secret":"billing"
		  }}]
		}')
	`, id)
	require.NoError(t, err)

	var hostConflict *service.SecretHostConflictError

	require.ErrorAs(
		t,
		writer.SetFromCtl(ctx, name, "outside.example", secondValue),
		&hostConflict,
	)
	require.Len(t, hostConflict.Usage, 1)
	require.True(t, hostConflict.Usage[0].Archived)
	require.ErrorAs(
		t,
		writer.DeleteFromCtl(ctx, name),
		new(*service.SecretInUseError),
	)
	require.NoError(t, writer.SetFromCtl(ctx, name, host, secondValue))

	value, savedHost, err := secrets.Get(ctx, name)
	require.NoError(t, err)
	require.Equal(t, secondValue, value)
	require.Equal(t, host, savedHost)
	require.Equal(t, "***", secret.Redact(secondValue))

	details, err := secrets.Metadata(ctx, uuid.UUID(metadata[0].ID.Bytes))
	require.NoError(t, err)
	require.Equal(t, actor.Login, details.UpdatedByLogin)
	require.False(t, details.UpdatedByID.Valid)
	require.Equal(t, int64(2), details.Revision)
	require.Len(t, details.Usage, 1)
	require.Equal(t, id, details.Usage[0].ReportID)
	require.True(t, details.Usage[0].Archived)

	_, err = pool.Exec(ctx, "delete from reports where id = $1", id)
	require.NoError(t, err)
	require.NoError(t, writer.DeleteFromCtl(ctx, name))
	require.ErrorIs(t, writer.DeleteFromCtl(ctx, name), models.ErrNotFound)

	var (
		actions      []string
		loggedValues bool
	)

	err = pool.QueryRow(ctx, `
		select array_agg(action order by action), bool_or(strpos(details::text, $3) > 0 or strpos(details::text, $4) > 0)
		from audit_events where method = 'ctl' and actor_login = $1 and request_id = $2 and actor_id is null
	`, actor.Login, actor.OpID, firstValue, secondValue).Scan(&actions, &loggedValues)
	require.NoError(t, err)
	require.Equal(
		t,
		[]string{"secret.create", "secret.delete", "secret.update"},
		actions,
	)
	require.False(t, loggedValues)
}

func TestPostgresCtlSecretDeleteWaitsForArchivedReportReference(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	ctx, cancel := context.WithTimeout(
		audit.WithActor(t.Context(), ctlActor()), 5*time.Second,
	)

	defer cancel()

	raw := []byte(strings.NewReplacer(
		`"active": true`, `"active": false`,
		`"card_uuid":`, `"secret": "billing", "card_uuid":`,
	).Replace(importReportDSL("orders", "")))

	var invalid *service.ReportValidationError

	err := service.NewReportWriter(pool, nil).Import(ctx, raw, nil, nil)
	require.ErrorAs(t, err, &invalid)
	require.Len(t, invalid.Result.Fields, 1)
	require.Equal(t, "secret_not_found", invalid.Result.Fields[0].Code)
	require.Equal(
		t,
		"/nodes/0/properties/secret",
		invalid.Result.Fields[0].Path,
	)

	cipher, err := secret.NewCipher(
		base64.StdEncoding.EncodeToString(make([]byte, 32)),
	)
	require.NoError(t, err)

	secrets := service.NewSecretWriter(pool, cipher)
	require.NoError(
		t,
		secrets.SetFromCtl(ctx, "billing", "example.test", "first"),
	)

	tx, err := pool.Begin(ctx)
	require.NoError(t, err)

	defer func() { _ = tx.Rollback(ctx) }()

	require.NoError(
		t,
		service.NewReportWriter(tx, nil).Import(ctx, raw, nil, nil),
	)

	_, err = tx.Exec(
		ctx,
		"update reports set archived = true where name = 'orders'",
	)
	require.NoError(t, err)

	blocker := tx.Conn().PgConn().PID()
	done := make(chan error, 1)

	go func() { done <- secrets.DeleteFromCtl(ctx, "billing") }()

	require.Eventually(t, func() bool {
		var blocked bool

		err := pool.QueryRow(ctx, `select exists (
			select 1 from pg_stat_activity
			where application_name = current_setting('application_name')
			and $1 = any(pg_blocking_pids(pid))
		)`, blocker).Scan(&blocked)

		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit(ctx))

	var inUse *service.SecretInUseError

	require.ErrorAs(t, <-done, &inUse)
	require.Len(t, inUse.Usage, 1)
	require.True(t, inUse.Usage[0].Archived)
}

func TestPostgresCtlScriptAuditOnlyOnInsert(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	scripts := service.NewScriptManager(pool, slog.New(slog.DiscardHandler))
	actor := ctlActor()
	ctx := audit.WithActor(t.Context(), actor)

	const name = "test.lua"

	require.NoError(t, scripts.SaveFromCtl(ctx, name, "return 'private body'"))
	require.NoError(
		t,
		scripts.SaveFromCtl(ctx, name, "ignored invalid replacement"),
	)
	require.ErrorIs(
		t,
		scripts.SaveFromCtl(ctx, "TEST.lua", "return 2"),
		models.ErrAlreadyExist,
	)

	value, err := store.NewScriptStore(pool).GetByName(ctx, name)
	require.NoError(t, err)
	require.Equal(t, "return 'private body'", value)

	var count int

	err = pool.QueryRow(ctx, `
		select count(*) from audit_events where method = 'ctl' and actor_login = $1 and request_id = $2
			and actor_id is null and action = 'script.save' and object_key = $3 and details = '{}'::jsonb
	`, actor.Login, actor.OpID, name).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	err = pool.QueryRow(ctx, `
		select count(*) from script_versions v join lua_scripts s on v.script_id = s.id
		where s.name = $1 and v.version = 1 and v.author_login = $2 and v.author_id is null
			and v.code = $3
	`, name, actor.Login, value).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	_, err = pool.Exec(
		ctx,
		`alter table audit_events add check (object_key <> 'rollback.lua')`,
	)
	require.NoError(t, err)
	require.Error(t, scripts.SaveFromCtl(ctx, "rollback.lua", "return 2"))

	_, err = store.NewScriptStore(pool).GetByName(ctx, "rollback.lua")
	require.ErrorIs(t, err, models.ErrNotFound)

	dir := t.TempDir()
	files := make([]string, 0, 4)

	for _, input := range []struct{ name, code string }{
		{"TEST.lua", "return 2"},
		{"syntax.lua", "function unfinished()"},
		{"rollback.lua", "return 2"},
		{"next.lua", "return 3"},
	} {
		file := filepath.Join(dir, input.name)
		require.NoError(t, os.WriteFile(file, []byte(input.code), 0o600))

		files = append(files, file)
	}

	err = saveScriptFiles(ctx, scripts, files, io.Discard)
	require.ErrorIs(t, err, models.ErrAlreadyExist)
	require.ErrorAs(t, err, new(*lua.CompileError))
	require.ErrorContains(t, err, "save script rollback.lua")

	value, err = store.NewScriptStore(pool).GetByName(ctx, "next.lua")
	require.NoError(t, err)
	require.Equal(t, "return 3", value)

	var redacted bool

	err = pool.QueryRow(ctx, `
		select count(*), bool_and(object_key = '' and details = '{}'::jsonb and actor_id is null)
		from audit_events where method = 'ctl' and actor_login = $1 and request_id = $2
			and action = 'script.save' and result = 'conflict'
	`, actor.Login, actor.OpID).Scan(&count, &redacted)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	require.True(t, redacted)
}
