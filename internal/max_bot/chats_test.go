package maxbot

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"prism/internal/shareddelivery"

	maxcli "github.com/max-messenger/max-bot-api-client-go/v2"
	"github.com/stretchr/testify/require"
)

func TestMaxUpdates(t *testing.T) {
	t.Parallel()

	const chatID int64 = -1009007199254740993

	var unavailable atomic.Bool

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/updates":
				_, _ = w.Write([]byte(`{"marker":345,"updates":[
				{"update_type":"bot_started","timestamp":1,"chat_id":123},
				{"update_type":"user_added","timestamp":2,"chat_id":123},
				{"update_type":"bot_added","timestamp":3,"chat_id":-1009007199254740993},
				{"update_type":"bot_removed","timestamp":4,"chat_id":-1009007199254740993}
			]}`))

			case "/chats/-1009007199254740993":
				if unavailable.Load() {
					w.WriteHeader(http.StatusBadGateway)

					return
				}

				_, _ = w.Write(
					[]byte(
						`{"chat_id":-1009007199254740993,"status":"active","title":"Склад","type":"chat"}`,
					),
				)

			default:
				http.NotFound(w, r)
			}
		}),
	)

	defer server.Close()

	bot, err := maxcli.NewApi("token", maxcli.WithBaseURL(server.URL))
	require.NoError(t, err)

	u := Updates{Bot: bot}
	ctx := t.Context()
	require.Error(
		t,
		u.Poll(
			ctx,
			func(shareddelivery.ChatEvent) error { return errors.New("db down") },
		),
	)
	require.Zero(t, u.marker)

	var events []shareddelivery.ChatEvent

	err = u.Poll(ctx, func(e shareddelivery.ChatEvent) error {
		events = append(events, e)

		return nil
	})
	require.NoError(t, err)
	require.EqualValues(t, 345, u.marker)
	require.Equal(t, []shareddelivery.ChatEvent{
		{
			Channel:    "max",
			ChatID:     chatID,
			Timestamp:  3,
			Added:      true,
			Membership: "member",
			Type:       "chat",
			Title:      "Склад",
		},
		{
			Channel:    "max",
			ChatID:     chatID,
			Timestamp:  4,
			Membership: "left",
			Type:       "chat",
		},
	}, events)

	unavailable.Store(true)

	var replay []shareddelivery.ChatEvent

	err = u.Poll(ctx, func(event shareddelivery.ChatEvent) error {
		replay = append(replay, event)

		return nil
	})
	require.NoError(t, err)
	require.Len(t, replay, 2)
	require.True(t, replay[0].Added)
	require.Equal(t, events[0].Timestamp, replay[0].Timestamp)
	require.Equal(t, "unknown", replay[0].Membership)
	require.Equal(t, events[1], replay[1])
}
