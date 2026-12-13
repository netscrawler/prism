package auth

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTelegramLinkLimiter(t *testing.T) {
	limiter := NewTelegramLinkLimiter()
	now := time.Unix(1000, 0)

	limiter.now = func() time.Time { return now }

	for range 5 {
		require.True(t, limiter.Allow(1))
	}

	require.False(t, limiter.Allow(1))
	require.True(t, limiter.Allow(2))

	now = now.Add(time.Minute)

	limiter.Cleanup()
	require.Empty(t, limiter.hits)
	require.True(t, limiter.Allow(1))
}
