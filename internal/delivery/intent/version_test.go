package intent

import (
	"context"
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
