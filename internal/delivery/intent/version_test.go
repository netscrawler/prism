package intent

import (
	"context"
	"strings"
	"testing"

	"prism/internal/db/sqlcgen"
	"prism/internal/models"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDestinationVersions(t *testing.T) {
	key := make([]byte, 32)
	bots := BotBindings{Telegram: "tg1", Max: "max1"}
	stamp := func(r models.Recipient) string {
		t.Helper()

		value, err := bots.Stamp(key, 12, r)
		require.NoError(t, err)

		return value
	}
	mail := models.Recipient{
		Type: models.EmailRecipient,
		Email: &models.EmailTemplate{
			Dest: []string{"to"},
			Copy: []string{"cc"},
		},
	}
	before := stamp(mail)

	mail.Email.Copy[0] = "cc2"
	require.NotEqual(t, before, stamp(mail))

	before = stamp(mail)
	mail.Email.Dest[0] = "to2"
	require.NotEqual(t, before, stamp(mail))

	chat := models.Recipient{
		Type:     models.TelegramRecipient,
		Chat:     &models.Chat{ChatID: 42},
		ThreadID: new(7),
	}

	before = stamp(chat)
	chat.Chat.IsActive = true
	bots.Max = "max2"

	require.Equal(t, before, stamp(chat))

	bots.Telegram = "tg2"

	require.NotEqual(t, before, stamp(chat))

	before = stamp(chat)
	chat.ThreadID = new(8)
	require.NotEqual(t, before, stamp(chat))

	before = stamp(chat)
	chat.Chat.ChatID = 43
	require.NotEqual(t, before, stamp(chat))

	before = stamp(chat)
	chat.Type = models.MaxRecipient
	require.NotEqual(t, before, stamp(chat))

	before = stamp(chat)
	bots.Max = "max3"

	require.NotEqual(t, before, stamp(chat))
}

func TestPostgresMissingDestinationStamp(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	id := uuid.New()
	_, err := pool.Exec(
		t.Context(),
		"insert into runs(id,kind,state,report_id,author_id) values ($1,'manual','running',$1,$1)",
		id,
	)
	require.NoError(t, err)

	ctx := WithRun(
		t.Context(),
		sqlcgen.New(pool),
		id,
		[]int32{12},
		&Destinations{},
		nil,
	)

	ctx = WithRecipient(
		ctx,
		0,
		models.Recipient{Type: models.SambaRecipient, RemotePath: new("old")},
	)
	err = Track(ctx, nil, func(context.Context) ([]string, error) {
		t.Fatal("unverified destination")

		return nil, nil
	})
	require.ErrorIs(t, err, errChanged)
	require.NoError(t, Blocked(ctx))

	var state string

	require.NoError(
		t,
		pool.QueryRow(ctx, "select state from delivery_intents where run_id=$1", id).
			Scan(&state),
	)
	require.Equal(t, "failed", state)
}

func TestPostgresQueuedChatAfterBotReplacement(t *testing.T) {
	pool := testpostgres.NewPool(t, "../../../migrations/init.sql")
	ctx := t.Context()
	_, err := pool.Exec(
		ctx,
		`insert into chats(public_id,chat_id,type,ch_type,membership)
 values ('00000000-0000-0000-0000-000000000001',42,'group','tg','member');
 insert into recipients(public_id,name,chat_id,type)
 select '00000000-0000-0000-0000-000000000002','team',id,'tg' from chats;
 insert into integration_settings(channel,active) values ('telegram','{"enabled":true,"bot_id":"101"}')`,
	)
	require.NoError(t, err)

	q := sqlcgen.New(pool)
	key, err := q.InitDeliveryVersionKey(ctx, make([]byte, 32))
	require.NoError(t, err)

	var id int32

	require.NoError(
		t,
		pool.QueryRow(ctx, "select id from recipients").Scan(&id),
	)

	chat := models.Recipient{
		Type: models.TelegramRecipient,
		Chat: &models.Chat{ChatID: 42},
	}
	stamp, err := BotBindings{}.Stamp(key, id, chat)
	require.NoError(t, err)

	dest := Destinations{Stamps: map[int32]string{id: stamp}}

	_, err = pool.Exec(
		ctx,
		`update integration_settings set active='{"enabled":true,"bot_id":"102"}'`,
	)
	require.NoError(t, err)
	require.NoError(t, dest.check(ctx, q, &id, chat))

	legacy := Destinations{
		Stamps: map[int32]string{id: strings.Repeat("a", 64)},
	}
	require.NoError(t, legacy.check(ctx, q, &id, chat))

	_, err = pool.Exec(ctx, "update chats set chat_id=43")
	require.NoError(t, err)
	require.ErrorIs(t, dest.check(ctx, q, &id, chat), errChanged)

	require.ErrorIs(t, legacy.check(ctx, q, &id, chat), errChanged)

	chat.Chat.ChatID = 43
	require.ErrorIs(t, dest.check(ctx, q, &id, chat), errChanged)
}
