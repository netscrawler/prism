package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDashboardLinkSettings(t *testing.T) {
	t.Parallel()

	past := time.Now().Add(-time.Hour)
	policy := DashboardLinkInput{Version: 1}

	for _, input := range []DashboardLinkCreate{
		{DashboardLinkInput: policy, Password: new("short")},
		{DashboardLinkInput: policy, Password: new("")},
		{DashboardLinkInput: policy, ExpiresAt: &past},
		{},
	} {
		require.Error(t, input.validate(1))
	}

	input := DashboardLinkCreate{DashboardLinkInput: policy}
	for _, origin := range []string{
		"http://portal.org", "https://*.org", "https://portal.org/",
		"https://domain:0", "https://portal.org; script-src *",
		"https://a.org https://b.org", "https://a.org?", "https://a.org#",
		"https://bad@a.org", "https://portal.org:65536", "https://a.org\n",
	} {
		input.FrameAncestors = []string{origin}
		require.Error(t, input.validate(1), origin)
	}

	input.FrameAncestors = []string{
		"https://portal.org",
		"https://portal.org:8443",
	}
	require.NoError(t, input.validate(1))
}
