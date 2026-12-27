package service

import (
	"context"
	"testing"

	"prism/internal/auth"
	"prism/internal/models"
	"prism/internal/shareddelivery"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresDeliveryListsOnlyInactiveTelegramChats(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	inactive, active, maxID := uuid.New(), uuid.New(), uuid.New()
	_, err := pool.Exec(ctx, `
		insert into chats (public_id, chat_id, title, type, description, is_active, ch_type, membership) values
		  ($1, 123, 'Orders', 'group', 'Daily', false, 'tg', 'member'),
		  ($2, 456, 'Active', 'group', '', true, 'tg', 'member'),
		  ($3, 123, 'Other', 'group', '', false, 'max', 'member'),
		  ($4, 457, 'Left', 'group', '', true, 'tg', 'left'),
		  ($5, 458, 'Unknown', 'group', '', true, 'tg', 'unknown')`, inactive, active, maxID, uuid.New(), uuid.New())
	require.NoError(t, err)

	delivery := NewDelivery(shareddelivery.NewStore(pool), nil)
	admin := uuid.New()
	_, adminErr := pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,password_hash)
 values ($1,'admin','Admin','local','admin','unused')`,
		admin,
	)
	require.NoError(t, adminErr)

	ctx = auth.WithPrincipal(ctx, auth.Principal{AccountID: admin})

	chats, err := delivery.ListChats(ctx)
	require.NoError(t, err)
	require.Len(t, chats, 3)
	require.Equal(t, "left", *chats[1].Membership)
	require.Equal(t, "unknown", *chats[2].Membership)
	require.Equal(t, inactive, chats[0].ID)
	require.Equal(t, "123", *chats[0].ChatID)
	require.Equal(t, models.ChatTypeTg, *chats[0].Channel)
	require.Equal(t, "group", *chats[0].Type)
	require.Equal(t, "Orders", *chats[0].Title)
	require.Equal(t, "Daily", *chats[0].Description)
	require.False(t, *chats[0].Active)

	chat, err := delivery.GetChat(ctx, active)
	require.NoError(t, err)
	require.True(t, *chat.Active)

	_, err = delivery.GetChat(ctx, maxID)
	require.ErrorIs(t, err, models.ErrNotFound)
}

func TestDeliveryRejectsRevokedPermission(t *testing.T) {
	t.Parallel()

	const telegramID = 123

	actor := auth.Principal{
		AccountID: uuid.New(), Role: auth.RoleEditor,
		Permissions: []string{string(auth.PermManageDelivery)},
	}
	ctx := auth.WithPrincipal(t.Context(), actor)
	lookup := func(_ context.Context, id int64) (auth.Principal, error) {
		require.EqualValues(t, telegramID, id)

		return auth.Principal{
			AccountID: actor.AccountID,
			Role:      auth.RoleEditor,
		}, nil
	}

	delivery := NewDelivery(nil, lookup)
	require.ErrorIs(
		t,
		delivery.ToggleCron(ctx, telegramID, uuid.New(), 1),
		auth.ErrInvalidCredentials,
	)
	require.ErrorIs(
		t,
		delivery.RemoveChat(ctx, telegramID, uuid.New(), 1),
		auth.ErrInvalidCredentials,
	)
}

func TestPostgresDeliveryListsRespectRevocation(t *testing.T) {
	t.Parallel()

	actor := auth.Principal{
		AccountID:   uuid.New(),
		Role:        auth.RoleEditor,
		Permissions: []string{"manage_delivery"},
	}
	ctx := auth.WithPrincipal(t.Context(), actor)
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	owner, cron := uuid.New(), uuid.New()
	_, err := pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,permissions,password_hash) values
 ($1,'editor','Editor','local','editor',array['manage_delivery'],'unused'),
 ($2,'owner','Owner','local','editor',array['manage_delivery'],'unused')`,
		actor.AccountID,
		owner,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into crons(public_id,name,cron,is_active,event_type)
 values($1,'daily','0 8 31 2 *',false,0)`,
		cron,
	)
	require.NoError(t, err)

	delivery := NewDelivery(
		shareddelivery.NewStore(pool),
		func(context.Context, int64) (auth.Principal, error) { return actor, nil },
	)

	_, err = pool.Exec(
		ctx,
		"update delivery_access set owner_id=$1,everyone_mask=5 where id=$2",
		owner,
		cron,
	)
	require.NoError(t, err)

	items, total, err := delivery.ListCrons(ctx, 10, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.True(t, items[0].Actions.Edit)

	// Даже при праве правки нельзя включить старое расписание на 31 февраля.
	var invalid *shareddelivery.ValidationError

	require.ErrorAs(
		t,
		delivery.ToggleCron(ctx, 123, cron, items[0].Revision),
		&invalid,
	)
	require.Len(t, invalid.Fields, 1)
	require.Equal(t, "impossible_date", invalid.Fields[0].Code)

	_, err = pool.Exec(
		ctx,
		"update delivery_access set everyone_mask=1 where id=$1",
		cron,
	)
	require.NoError(t, err)
	require.ErrorIs(
		t,
		delivery.ToggleCron(ctx, 123, cron, items[0].Revision),
		auth.ErrPermissionDenied,
	)

	var enabled bool

	require.NoError(
		t,
		pool.QueryRow(ctx, "select is_active from crons where public_id=$1", cron).
			Scan(&enabled),
	)
	require.False(t, enabled)

	_, err = pool.Exec(
		ctx,
		"update delivery_access set everyone_mask=0 where id=$1",
		cron,
	)
	require.NoError(t, err)

	_, total, err = delivery.ListCrons(ctx, 10, 0)
	require.NoError(t, err)
	require.Zero(t, total)
}
