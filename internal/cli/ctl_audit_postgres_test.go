package cli

import (
	"encoding/base64"
	"testing"

	"support_bot/internal/audit"
	"support_bot/internal/models"
	"support_bot/internal/pkg/secret"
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

	writer := service.NewSecretWriter(pool, cipher, nil)
	actor := ctlActor()
	ctx := audit.WithActor(t.Context(), actor)
	require.NoError(
		t,
		writer.SetFromCtl(ctx, name, " BÜCHER.example ", firstValue),
	)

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

	secrets := store.NewSecretStore(pool, cipher)
	value, savedHost, err := secrets.Get(ctx, name)
	require.NoError(t, err)
	require.Equal(t, secondValue, value)
	require.Equal(t, host, savedHost)

	metadata, count, err := secrets.ListMetadata(ctx, name, 1, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), count)
	require.Len(t, metadata, 1)
	require.Equal(t, actor.Login, metadata[0].UpdatedByLogin)
	require.Equal(t, int64(2), metadata[0].Revision)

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

func TestPostgresCtlScriptAuditOnlyOnInsert(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	scripts := store.NewScriptStore(pool)
	actor := ctlActor()
	ctx := audit.WithActor(t.Context(), actor)

	const name = "test.lua"

	require.NoError(t, scripts.Save(ctx, name, "return 'private body'"))
	require.NoError(t, scripts.Save(ctx, name, "return 'ignored replacement'"))

	value, err := scripts.GetByName(ctx, name)
	require.NoError(t, err)
	require.Equal(t, "return 'private body'", value)

	var count int

	err = pool.QueryRow(ctx, `
		select count(*) from audit_events where method = 'ctl' and actor_login = $1 and request_id = $2
			and actor_id is null and action = 'script.save' and object_key = $3 and details = '{}'::jsonb
	`, actor.Login, actor.OpID, name).Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	_, err = pool.Exec(
		ctx,
		`alter table audit_events add check (object_key <> 'rollback.lua')`,
	)
	require.NoError(t, err)
	require.Error(t, scripts.Save(ctx, "rollback.lua", "return 2"))

	_, err = scripts.GetByName(ctx, "rollback.lua")
	require.ErrorIs(t, err, models.ErrNotFound)
}
