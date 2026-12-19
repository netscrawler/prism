package runqueue

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreviewFingerprint(t *testing.T) {
	request := RunRequest{
		Mode:        "preview",
		DSL:         []byte(`{"schema_version":2}`),
		PreviewNode: "source",
	}
	legacy, err := request.fingerprint()
	require.NoError(t, err)
	require.Equal(
		t,
		"9101823918b67f775bd63f9c58ac52b7ecfb73784b44bd62039ff8570f1f0524",
		hex.EncodeToString(legacy[:]),
	)

	request.Scope = "branch"

	branch, err := request.fingerprint()
	require.NoError(t, err)
	require.NotEqual(t, legacy, branch)
}
