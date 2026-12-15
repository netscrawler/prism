package keys

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidate(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"а", "Два слова", strings.Repeat("ж", 128)} {
		require.NoError(t, Validate(key), "%q", key)
	}

	for _, key := range []string{
		"", " left", "right ", "\u00A0ключ", "ключ\u2003",
		"two\nlines", "control\u0085inside", "\xff",
		strings.Repeat("ж", 129),
	} {
		require.Error(t, Validate(key), "%q", key)
	}
}
