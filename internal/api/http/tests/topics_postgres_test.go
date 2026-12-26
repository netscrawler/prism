package tests

import (
	"context"
	"net/http"
	"testing"

	"prism/internal/auth"
	"prism/internal/shareddelivery"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type forumStub struct {
	reason  string
	calls   int
	chat    int64
	name    string
	failure error
	during  func()
}

func (b *forumStub) CheckForum(context.Context, int64) (string, error) {
	return b.reason, nil
}

func (b *forumStub) CreateTopic(
	_ context.Context,
	chat int64,
	name string,
) (int32, error) {
	b.calls++
	if b.during != nil {
		during := b.during

		b.during = nil
		during()
	}

	b.chat, b.name = chat, name

	if b.failure != nil {
		return 0, b.failure
	}

	return 42, nil
}

func TestPostgresTelegramTopics(t *testing.T) {
	t.Parallel()

	f := newSharedEntityFixture(t)
	id, other := uuid.NewString(), uuid.NewString()
	_, err := f.pool.Exec(
		t.Context(),
		`insert into chats(public_id,chat_id,ch_type,type,is_active,membership)
 values ($1,-123,'tg','supergroup',true,'member'),($2,-123,'max','group',true,'member')`,
		id,
		other,
	)
	require.NoError(t, err)

	f.assignChats(t)

	path := "/chats/" + id + "/topics"

	const body = `{"name":"Ночная смена"}`

	key := uuid.NewString()

	f.call(t, http.MethodGet, "/chats/"+other+"/topics", "", "", 404)
	f.call(t, http.MethodPost, path, body, "", 400)
	f.call(t, http.MethodPost, path, `{"name":" "}`, key, 422)

	reader := f

	reader.actor.Permissions = auth.EffectivePermissions(auth.RoleEditor, nil)
	reader.call(t, http.MethodPost, path, body, key, 403)
	require.Contains(
		t,
		reader.call(t, http.MethodGet, path, "", "", 200).Body.String(),
		`"creation":"forbidden"`,
	)

	for _, reason := range []string{"not_forum", "bot_forbidden"} {
		f.bot.reason = reason
		require.Contains(
			t,
			f.call(t, http.MethodPost, path, body, key, 422).Body.String(),
			reason,
		)
	}

	require.Zero(t, f.bot.calls)

	f.bot.reason = ""

	f.bot.during = func() {
		require.Contains(
			t,
			f.call(t, http.MethodPost, path, body, key, 409).Body.String(),
			"topic_pending",
		)
	}

	created := f.call(t, http.MethodPost, path, body, key, 201)
	require.JSONEq(
		t,
		`{"thread_id":42,"name":"Ночная смена","closed":false}`,
		created.Body.String(),
	)
	require.Equal(t, int64(-123), f.bot.chat)
	require.Equal(t, "Ночная смена", f.bot.name)
	require.JSONEq(
		t,
		`{"items":[{"thread_id":42,"name":"Ночная смена","closed":false}],"complete":false,"creation":"allowed"}`,
		f.call(t, http.MethodGet, path, "", "", 200).Body.String(),
	)

	f.bot.reason = "not_forum"
	require.JSONEq(
		t,
		created.Body.String(),
		f.call(t, http.MethodPost, path, body, key, 201).Body.String(),
	)
	f.call(t, http.MethodPost, path, `{"name":"Другая"}`, key, 409)
	require.Equal(t, 1, f.bot.calls)

	f.bot.reason = ""
	f.bot.failure = context.DeadlineExceeded
	key = uuid.NewString()
	f.call(t, http.MethodPost, path, body, key, 502)
	require.Contains(
		t,
		f.call(t, http.MethodPost, path, body, key, 409).Body.String(),
		"topic_pending",
	)
	require.Equal(t, 2, f.bot.calls)

	f.bot.failure = shareddelivery.ErrTopicRejected
	key = uuid.NewString()

	for range 2 {
		require.Contains(
			t,
			f.call(t, http.MethodPost, path, body, key, 422).Body.String(),
			"topic_rejected",
		)
	}

	require.Equal(t, 3, f.bot.calls)
}
