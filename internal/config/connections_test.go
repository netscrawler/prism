package config_test

import (
	"testing"
	"time"

	"support_bot/internal/config"
	"support_bot/internal/connection"

	"github.com/stretchr/testify/require"
)

func TestConnectionEntriesIncludeOnlyConfiguredSingletons(t *testing.T) {
	t.Parallel()

	cfg := config.Config{
		Jira:       connection.JiraConfig{Timeout: time.Minute},
		AppMetrica: connection.AppMetricaConfig{Timeout: time.Minute},
	}
	require.Empty(t, cfg.ConnectionEntries())

	cfg.Jira.JiraHost = "https://jira.example"
	cfg.AppMetrica.OAuthToken = "test-token"
	cfg.MetabaseDomain = "https://metabase.example"

	entries := cfg.ConnectionEntries()
	require.Len(t, entries, 3)
	require.Equal(
		t,
		[]connection.Kind{
			connection.Metabase,
			connection.Jira,
			connection.AppMetrica,
		},
		[]connection.Kind{entries[0].Kind, entries[1].Kind, entries[2].Kind},
	)

	for _, entry := range entries {
		require.Equal(t, connection.DefaultName, entry.Name)
	}
}

func TestRuntimeValidationDefersJiraConnectionValidation(t *testing.T) {
	t.Parallel()

	cfg := validMinimal()

	cfg.Jira.JiraHost = "https://jira.example"

	require.NoError(t, cfg.ValidateRuntime())
	require.ErrorContains(t, cfg.Validate(), "jira.auth_token")
}
