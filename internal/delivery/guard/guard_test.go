package guard

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChatRevokedBetweenAttempts(t *testing.T) {
	run := WithCheck(t.Context(), func(context.Context) error { return nil })

	var denied error

	chat := WithChatCheck(run, func(context.Context) error { return denied })
	calls := 0
	send := func(context.Context) error {
		calls++

		return nil
	}
	require.NoError(t, Attempt(chat, false, send))

	denied = errors.New("bot left")
	require.ErrorIs(t, Attempt(chat, true, send), denied)

	confirmed, err := Outcome(run)
	require.NoError(t, err)
	require.False(t, confirmed)
	require.NoError(t, Attempt(run, true, send))
	require.Equal(t, 2, calls)
}
