package auth

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidMailbox(t *testing.T) {
	require.True(t, ValidMailbox("user+reports@example.org"))

	for _, value := range []string{"", "bad", "a@b, c@d", "Name <a@b>", "a@b (name)", "a@b\r\nBcc: other@host", "a\u0085@b", " a@example.org"} {
		require.False(t, ValidMailbox(value), value)
	}
}
