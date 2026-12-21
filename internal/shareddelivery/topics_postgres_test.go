package shareddelivery

import (
	"testing"

	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/testpostgres"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPostgresTopics(t *testing.T) {
	t.Parallel()

	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	actor, first, second := uuid.New(), uuid.New(), uuid.New()
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{AccountID: actor})

	ctx = audit.WithActor(
		ctx,
		audit.Actor{ID: actor, Method: audit.MethodToken},
	)

	_, err := pool.Exec(
		ctx,
		`insert into accounts(id,login,display_name,source,role,password_hash)
 values ($1,'admin','Admin','local','admin','unused')`,
		actor,
	)
	require.NoError(t, err)

	_, err = pool.Exec(
		ctx,
		`insert into chats(public_id,chat_id,type,membership)
 values ($1,-101,'supergroup','member'),($2,-102,'supergroup','member')`,
		first,
		second,
	)
	require.NoError(t, err)

	store := NewStore(pool)
	change := TopicEvent{
		ChatID:    -101,
		ThreadID:  8,
		Timestamp: 1,
		UpdateID:  3,
		Closed:    new(true),
	}
	require.NoError(t, store.ApplyTopic(ctx, change))

	topics, err := store.ListTopics(ctx, first)
	require.NoError(t, err)
	require.Empty(t, topics)

	change.Name, change.Closed, change.UpdateID = "Смена", nil, 2
	require.NoError(t, store.ApplyTopic(ctx, change))

	store = NewStore(pool)
	change.Name, change.Closed, change.UpdateID = "Вчера", new(false), 1
	require.NoError(t, store.ApplyTopic(ctx, change))

	change.ChatID = -102
	require.NoError(t, store.ApplyTopic(ctx, change))
	require.NoError(t, store.ApplyTopic(ctx, change))

	topics, err = store.ListTopics(ctx, first)
	require.NoError(t, err)
	require.Equal(
		t,
		[]Topic{{ThreadID: 8, Name: "Смена", Closed: true}},
		topics,
	)

	topics, err = store.ListTopics(ctx, second)
	require.NoError(t, err)
	require.Equal(t, []Topic{{ThreadID: 8, Name: "Вчера"}}, topics)

	input := WriteInput{
		Recipient: RecipientInput{
			Name:                    "Смена",
			Type:                    "tg",
			ChatID:                  new(first.String()),
			ThreadID:                new(int32(8)),
			NeedDeleteAfterEndOfDay: new(false),
		},
	}

	_, err = store.Create(ctx, Recipient, input)
	require.ErrorAs(t, err, new(*ValidationError))

	change.ChatID, change.Name, change.UpdateID = -101, "", 4
	require.NoError(t, store.ApplyTopic(ctx, change))

	rec, err := store.Create(ctx, Recipient, input)
	require.NoError(t, err)

	_, err = pool.Exec(ctx, "delete from telegram_topics")
	require.NoError(t, err)

	input.Recipient.NeedDeleteAfterEndOfDay = new(true)

	updated, _, err := store.Update(ctx, Recipient, rec.ID, rec.Revision, input)
	require.NoError(t, err)
	require.Equal(t, rec.ThreadID, updated.ThreadID)

	input.Recipient.ChatID = new(second.String())
	_, _, err = store.Update(ctx, Recipient, rec.ID, updated.Revision, input)
	require.ErrorAs(t, err, new(*ValidationError))

	key := uuid.NewString()
	reserve := func(chat uuid.UUID, name string) (*Topic, error) {
		return NewStore(pool).ReserveTopic(ctx, actor, chat, key, name)
	}
	results := make(chan error, 2)

	for range 2 {
		go func() {
			_, reserveErr := reserve(first, "День")
			results <- reserveErr
		}()
	}

	require.ElementsMatch(
		t,
		[]error{nil, ErrTopicPending},
		[]error{<-results, <-results},
	)

	_, err = reserve(second, "День")
	require.ErrorIs(t, err, ErrKeyConflict)

	_, err = reserve(first, "Ночь")
	require.ErrorIs(t, err, ErrKeyConflict)

	change.Name, change.Closed = "Смена", new(true)
	require.NoError(t, store.ApplyTopic(ctx, change))

	created := Topic{ThreadID: 8, Name: "День"}
	require.NoError(t, store.FinishTopic(ctx, actor, first, key, created))

	result, err := reserve(first, "День")
	require.NoError(t, err)
	require.Equal(t, &created, result)

	var count int

	err = pool.QueryRow(ctx, "select count(*) from audit_events where action='chat.topic_create' and object_key=$1", first.String()).
		Scan(&count)
	require.NoError(t, err)
	require.Equal(t, 1, count)

	topics, err = store.ListTopics(ctx, first)
	require.NoError(t, err)
	require.Equal(
		t,
		[]Topic{{ThreadID: 8, Name: "Смена", Closed: true}},
		topics,
	)
}
