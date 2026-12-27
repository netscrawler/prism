package tgbot

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"testing"

	"prism/internal/shareddelivery"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	"github.com/stretchr/testify/require"
)

func TestTelegramMembership(t *testing.T) {
	t.Parallel()

	const botID = 1234567890

	chat := telego.Chat{
		ID:    -1009007199254740993,
		Type:  telego.ChatTypeSupergroup,
		Title: "Склад",
	}
	bot := telego.User{ID: botID, IsBot: true}
	member := &telego.ChatMemberRestricted{User: bot, IsMember: true}
	change := &telego.ChatMemberUpdated{
		Chat:          chat,
		Date:          123,
		NewChatMember: member,
	}
	update := telego.Update{UpdateID: 7, MyChatMember: change}
	event, ok := chatEvent(botID, update)
	require.True(t, ok)
	require.Equal(
		t,
		shareddelivery.ChatEvent{
			Channel:    "tg",
			ChatID:     chat.ID,
			Type:       chat.Type,
			Title:      chat.Title,
			Membership: "member",
			Timestamp:  123000,
			UpdateID:   7,
		},
		event,
	)

	member.IsMember = false
	event, ok = chatEvent(botID, update)
	require.True(t, ok)
	require.Equal(t, "left", event.Membership)

	_, ok = chatEvent(botID+1, update)
	require.False(t, ok)

	change.Chat.Type = telego.ChatTypePrivate
	_, ok = chatEvent(botID, update)
	require.False(t, ok)
}

func TestTelegramUpdates(t *testing.T) {
	t.Parallel()

	const token = "1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc"

	caller := testAPICaller(
		func(_ context.Context, url string, data *ta.RequestData) (*ta.Response, error) {
			switch path.Base(url) {
			case "getChatMember":
				return &ta.Response{
					Ok: true,
					Result: json.RawMessage(
						`{"status":"member","user":{"id":1234567890}}`,
					),
				}, nil

			case "getChat":
				return &ta.Response{
					Ok: true,
					Result: json.RawMessage(
						`{"id":-123,"type":"group","title":"Склад"}`,
					),
				}, nil

			case "getMe":
				return &ta.Response{
					Ok:     true,
					Result: json.RawMessage(`{"id":1234567890,"is_bot":true}`),
				}, nil
			}

			var params telego.GetUpdatesParams

			require.Equal(t, "getUpdates", path.Base(url))
			require.NoError(t, json.Unmarshal(data.BodyRaw, &params))
			require.Contains(t, params.AllowedUpdates, "my_chat_member")

			return &ta.Response{Ok: true, Result: json.RawMessage(`[
			{"update_id":4,"message":{"text":"/help"}},
			{"update_id":5,"my_chat_member":{"chat":{"id":-123,"type":"group","title":"Склад"},"date":123,
			"old_chat_member":{"status":"left","user":{"id":1234567890}},
			"new_chat_member":{"status":"member","user":{"id":1234567890}}}}
		]`)}, nil
		},
	)
	bot, err := telego.NewBot(
		token,
		telego.WithAPICaller(caller),
		telego.WithHealthCheck(t.Context()),
	)
	require.NoError(t, err)

	messages := make(chan telego.Update, 2)
	source := Updates{Bot: bot, Commands: messages}

	info, err := source.Lookup(t.Context(), -123)
	require.NoError(t, err)
	require.Equal(t, "member", info.Membership)
	require.Equal(t, "Склад", info.Title)

	_, err = source.Lookup(t.Context(), -124)
	require.Error(t, err)

	source.Check = func(context.Context) error { return errors.New("lease lost") }
	require.ErrorContains(t, source.Poll(t.Context(), nil), "lease lost")
	require.Empty(t, messages)

	source.Check = nil

	source.expected = 2
	require.ErrorContains(t, source.Poll(t.Context(), nil), "gap")
	require.Equal(t, 4, source.offset)

	err = source.Poll(
		t.Context(),
		func(shareddelivery.ChatEvent) error { return errors.New("db down") },
	)
	require.Error(t, err)
	require.Equal(t, 5, source.offset)
	require.Len(t, messages, 1)
	require.Equal(t, "/help", (<-messages).Message.Text)
	require.NoError(
		t,
		source.Poll(t.Context(), func(event shareddelivery.ChatEvent) error {
			require.Equal(t, "member", event.Membership)

			return nil
		}),
	)
	require.Equal(t, 6, source.offset)
	require.Empty(t, messages)
}

func TestTelegramUpdateIDAfterIdle(t *testing.T) {
	t.Parallel()

	responses := []string{
		`[{"update_id":500,"message":{"text":"/help"}}]`,
		`[]`,
		`[{"update_id":20,"message":{"text":"/start"}}]`,
	}

	var offsets []int

	caller := testAPICaller(
		func(_ context.Context, _ string, data *ta.RequestData) (*ta.Response, error) {
			var params telego.GetUpdatesParams

			require.NoError(t, json.Unmarshal(data.BodyRaw, &params))

			result := responses[len(offsets)]

			offsets = append(offsets, params.Offset)

			return &ta.Response{Ok: true, Result: json.RawMessage(result)}, nil
		},
	)
	bot, err := telego.NewBot(
		"1234567890:aaaabbbbaaaabbbbaaaabbbbaaaabbbbccc",
		telego.WithAPICaller(caller),
	)
	require.NoError(t, err)

	messages := make(chan telego.Update, 2)
	source := Updates{Bot: bot, Commands: messages}

	for range responses {
		require.NoError(t, source.Poll(t.Context(), nil))
	}

	require.Equal(t, []int{0, 501, 0}, offsets)
	require.Len(t, messages, 2)
	require.Equal(t, 500, (<-messages).UpdateID)
	require.Equal(t, 20, (<-messages).UpdateID)
}
