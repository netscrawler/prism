package runqueue

import (
	"encoding/hex"
	"testing"

	"github.com/google/uuid"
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

	request.DraftID = uuid.New()

	draft, err := request.fingerprint()
	require.NoError(t, err)
	require.NotEqual(t, branch, draft)

	request.ReportID = uuid.New()

	other, err := request.fingerprint()
	require.NoError(t, err)
	require.NotEqual(t, draft, other)
}

func TestSourceSampleFingerprint(t *testing.T) {
	request := RunRequest{
		Mode:        "preview",
		Scope:       "branch",
		PreviewNode: "source",
	}
	legacy, err := request.fingerprint()
	require.NoError(t, err)

	sample := SourceSample{
		Mode:      "auto",
		SessionID: uuid.New(),
		DraftID:   uuid.New(),
	}

	request.Sample = &sample

	original, err := request.fingerprint()
	require.NoError(t, err)
	require.NotEqual(t, legacy, original)

	for _, change := range []func(*SourceSample){
		func(s *SourceSample) { s.Mode = "manual" },
		func(s *SourceSample) { s.SessionID = uuid.New() },
		func(s *SourceSample) { s.DraftID = uuid.New() },
	} {
		other := sample
		change(&other)

		request.Sample = &other

		value, err := request.fingerprint()
		require.NoError(t, err)
		require.NotEqual(t, original, value)
	}
}

// @D08 № 051/2.
func TestSampleRunsFingerprint(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	r := RunRequest{SampleRuns: map[string]uuid.UUID{"a": a, "b": b}}
	first, err := r.fingerprint()
	require.NoError(t, err)

	r.SampleRuns = map[string]uuid.UUID{"b": b, "a": a}

	replay, err := r.fingerprint()
	require.NoError(t, err)
	require.Equal(t, first, replay)

	r.SampleRuns["a"] = uuid.New()

	changed, err := r.fingerprint()
	require.NoError(t, err)
	require.NotEqual(t, first, changed)
}
