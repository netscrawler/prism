package tgbot

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"testing"

	"prism/internal/auth"
	"prism/internal/shareddelivery"
	"prism/internal/tg_bot/handlers"
	"prism/internal/tg_bot/middlewares"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	th "github.com/mymmrac/telego/telegohandler"
	"github.com/stretchr/testify/require"
)

const (
	topicToken = "1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc"
)

func TestTopicBot(t *testing.T) {
	t.Parallel()

	forum, manage := true, true
	calls := 0
	caller := testAPICaller(
		func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			var result any

			switch path.Base(url) {
			case "getMe":
				result = telego.User{ID: 1234567890, IsBot: true}
			case "getChat":
				require.JSONEq(t, `{"chat_id":-123}`, string(data.BodyRaw))

				result = telego.ChatFullInfo{
					ID:      -123,
					Type:    telego.ChatTypeSupergroup,
					IsForum: forum,
				}

			case "getChatMember":
				require.JSONEq(
					t,
					`{"chat_id":-123,"user_id":1234567890}`,
					string(data.BodyRaw),
				)

				result = telego.ChatMemberAdministrator{
					Status:          "administrator",
					User:            telego.User{ID: 1234567890},
					CanManageTopics: manage,
				}

			case "createForumTopic":
				calls++

				require.JSONEq(
					t,
					`{"chat_id":-123,"name":"Общий отчёт"}`,
					string(data.BodyRaw),
				)

				if calls == 3 {
					return &ta.Response{
						Ok: false,
						Error: &ta.Error{
							ErrorCode:   403,
							Description: "Forbidden",
						},
					}, nil
				}

				if calls > 1 {
					return nil, errors.New("response lost")
				}

				result = telego.ForumTopic{
					MessageThreadID: 42,
					Name:            "Общий отчёт",
				}

			default:
				t.Fatalf("unexpected method %s", path.Base(url))
			}

			raw, err := json.Marshal(result)
			require.NoError(t, err)

			return &ta.Response{Ok: true, Result: raw}, nil
		},
	)
	bot, err := telego.NewBot(
		topicToken,
		telego.WithAPICaller(caller),
		telego.WithHealthCheck(t.Context()),
	)
	require.NoError(t, err)

	client := TopicBot{
		Bot:     bot,
		Current: func(context.Context) bool { return true },
	}
	check := func(want string) {
		t.Helper()

		got, checkErr := client.CheckForum(t.Context(), -123)
		require.NoError(t, checkErr)
		require.Equal(t, want, got)
	}
	check("")

	manage = false

	check("bot_forbidden")

	forum = false

	check("not_forum")
	require.Zero(t, calls)

	id, err := client.CreateTopic(t.Context(), -123, "Общий отчёт")
	require.NoError(t, err)
	require.EqualValues(t, 42, id)

	_, err = client.CreateTopic(t.Context(), -123, "Общий отчёт")
	require.Error(t, err)
	require.Equal(t, 2, calls)

	_, err = client.CreateTopic(t.Context(), -123, "Общий отчёт")
	require.ErrorIs(t, err, shareddelivery.ErrTopicRejected)

	client.Current = func(context.Context) bool { return false }

	check("bot_forbidden")

	_, err = client.CreateTopic(t.Context(), -123, "Общий отчёт")
	require.ErrorIs(t, err, shareddelivery.ErrTopicRejected)
	require.Equal(t, 3, calls)
}

func TestTopicUpdates(t *testing.T) {
	t.Parallel()

	caller := testAPICaller(
		func(_ context.Context, _ string, _ *ta.RequestData) (*ta.Response, error) {
			return &ta.Response{Ok: true, Result: json.RawMessage(`[
 {"update_id":4,"message":{"date":100,"chat":{"type":"supergroup","id":-123,"is_forum":true},"message_thread_id":42,"forum_topic_created":{"name":"One"}}},
 {"update_id":5,"message":{"date":101,"chat":{"type":"supergroup","id":-123,"is_forum":true},"message_thread_id":42,"forum_topic_edited":{"name":"Two"}}},
 {"update_id":6,"message":{"date":102,"chat":{"type":"supergroup","id":-123,"is_forum":true},"message_thread_id":42,"forum_topic_closed":{}}},
 {"update_id":7,"message":{"date":103,"chat":{"type":"supergroup","id":-123,"is_forum":true},"message_thread_id":42,"forum_topic_edited":{}}},
 {"update_id":8,"message":{"date":104,"chat":{"type":"supergroup","id":-123,"is_forum":true},"message_thread_id":42,"forum_topic_reopened":{}}}
 ]`)}, nil
		},
	)
	bot, err := telego.NewBot(topicToken, telego.WithAPICaller(caller))
	require.NoError(t, err)

	var events []shareddelivery.TopicEvent

	blocked := true
	source := Updates{
		Bot:      bot,
		Commands: make(chan telego.Update, 6),
		ApplyTopic: func(_ context.Context, event shareddelivery.TopicEvent) error {
			if blocked {
				return errors.New("db down")
			}

			events = append(events, event)

			return nil
		},
	}
	require.ErrorContains(t, source.Poll(t.Context(), nil), "db down")

	blocked = false

	require.NoError(t, source.Poll(t.Context(), nil))
	require.Equal(t, 9, source.offset)
	require.Equal(t, []shareddelivery.TopicEvent{
		{
			ChatID:    -123,
			ThreadID:  42,
			Name:      "One",
			Timestamp: 100,
			UpdateID:  4,
			Closed:    new(false),
		},
		{ChatID: -123, ThreadID: 42, Name: "Two", Timestamp: 101, UpdateID: 5},
		{
			ChatID:    -123,
			ThreadID:  42,
			Timestamp: 102,
			UpdateID:  6,
			Closed:    new(true),
		},
		{
			ChatID:    -123,
			ThreadID:  42,
			Timestamp: 104,
			UpdateID:  8,
			Closed:    new(false),
		},
	}, events)
}

func TestRegisterTopic(t *testing.T) {
	t.Parallel()

	var replies []telego.SendMessageParams

	caller := testAPICaller(
		func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			require.Equal(t, "sendMessage", path.Base(url))

			var msg telego.SendMessageParams

			require.NoError(t, json.Unmarshal(data.BodyRaw, &msg))

			replies = append(replies, msg)

			return &ta.Response{Ok: true, Result: json.RawMessage(`{}`)}, nil
		},
	)
	bot, err := telego.NewBot(topicToken, telego.WithAPICaller(caller))
	require.NoError(t, err)

	bh, err := th.NewBotHandler(bot, make(chan telego.Update))
	require.NoError(t, err)

	p := auth.Principal{
		Role:        auth.RoleEditor,
		Permissions: []string{"manage_delivery"},
	}

	var lookupErr error

	mw := middlewares.NewMw(
		func(_ context.Context, id int64) (auth.Principal, error) {
			require.EqualValues(t, 11, id)

			return p, lookupErr
		},
	)

	var events []shareddelivery.TopicEvent

	NewRouter(
		bh,
		handlers.NewAdminHandler(bot, nil, nil),
		handlers.NewUserHandler(bot, nil),
		mw,
		nil,
		nil,
		func(_ context.Context, event shareddelivery.TopicEvent) error {
			events = append(events, event)

			return nil
		},
	)

	msg := telego.Message{
		Date: 100,
		Chat: telego.Chat{
			ID:      -123,
			Type:    "supergroup",
			IsForum: true,
		},
		IsTopicMessage:  true,
		MessageThreadID: 42,
		Text:            "/topic Старая тема",
		From:            &telego.User{ID: 11},
	}
	send := func(m telego.Message) {
		t.Helper()
		require.NoError(
			t,
			bh.BaseGroup().
				HandleUpdate(t.Context(), bot, telego.Update{UpdateID: 7, Message: &m}),
		)
	}
	send(msg)
	require.Equal(
		t,
		[]shareddelivery.TopicEvent{
			{
				ChatID:    -123,
				ThreadID:  42,
				Name:      "Старая тема",
				Timestamp: 100,
				UpdateID:  7,
			},
		},
		events,
	)
	require.Len(t, replies, 1)
	require.Equal(t, 42, replies[0].MessageThreadID)
	require.Contains(t, replies[0].Text, "зарегистрирована")

	invalid := msg

	invalid.Chat.IsForum = false
	send(invalid)

	invalid = msg
	invalid.IsTopicMessage = false
	send(invalid)

	invalid = msg
	invalid.SenderChat = &msg.Chat
	send(invalid)

	invalid = msg
	invalid.Text = "/topic"
	send(invalid)

	p.Permissions = nil

	send(msg)

	lookupErr = auth.ErrInvalidCredentials

	send(msg)
	require.Len(t, events, 1)
	require.Len(t, replies, 2)
	require.Contains(t, replies[1].Text, "Укажите название")
}
