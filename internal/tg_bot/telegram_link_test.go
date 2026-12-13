package tgbot

import (
	"context"
	"testing"

	"support_bot/internal/auth"

	"github.com/mymmrac/telego"
	"github.com/stretchr/testify/require"
)

func TestTelegramLinkReply(t *testing.T) {
	limiter := auth.NewTelegramLinkLimiter()
	calls := 0
	apply := func(_ context.Context, code string, telegramID int64) error {
		calls++

		require.Equal(t, "code", code)
		require.Equal(t, int64(50), telegramID)

		return auth.ErrInvalidTelegramLinkCode
	}

	msg := telego.Message{
		Chat: telego.Chat{Type: telego.ChatTypeSupergroup, ID: -1},
		From: &telego.User{ID: 50},
		Text: "/link@bot code",
	}
	require.Equal(
		t,
		linkPrivateChat,
		telegramLinkReply(t.Context(), msg, limiter, apply),
	)
	require.Zero(t, calls)

	msg.Chat.Type = telego.ChatTypePrivate
	for range 6 {
		require.Equal(
			t,
			linkInvalidCode,
			telegramLinkReply(t.Context(), msg, limiter, apply),
		)
	}

	require.Equal(t, 5, calls)
}

func TestTelegramLinkConflictReply(t *testing.T) {
	msg := telego.Message{
		Chat: telego.Chat{Type: telego.ChatTypePrivate, ID: 50},
		From: &telego.User{ID: 50},
		Text: "/link code",
	}
	apply := func(context.Context, string, int64) error { return auth.ErrTelegramAlreadyLinked }
	require.Equal(
		t,
		linkConflict,
		telegramLinkReply(
			t.Context(),
			msg,
			auth.NewTelegramLinkLimiter(),
			apply,
		),
	)
}
