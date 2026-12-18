package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRemovedCommands проверяет отказ до подключения к БД и чтения файлов.
func TestRemovedCommands(t *testing.T) {
	for _, cmd := range []string{
		"apply", "export", "validate", "create", "script", "secret",
		"user", "link", "connections", "maintenance",
	} {
		err := execute([]string{"ctl", cmd, "-config", "missing.yaml"})
		require.ErrorContains(t, err, "/api/v1", cmd)
	}

	for _, args := range [][]string{
		{"run", "ctl"},
		{"run", "--after-restore", "ctl"},
		{"-config", "missing.yaml", "apply"},
		{"config", "update", "-config", "missing.yaml", "ctl"},
	} {
		require.ErrorContains(t, execute(args), "unexpected positional", args)
	}
}

func TestStartupCommands(t *testing.T) {
	t.Chdir(t.TempDir())

	for _, args := range [][]string{
		{"-config", "missing.yaml"},
		{"run", "-config", "missing.yaml"},
		{"run", "--after-restore", "-config", "missing.yaml"},
		{"config", "validate", "-config", "missing.yaml"},
		{"config", "update", "-config", "missing.yaml"},
	} {
		require.ErrorContains(t, execute(args), "load config", args)
	}

	require.NoFileExists(t, "missing.yaml")

	t.Setenv("PRISM_BOOTSTRAP_ADMIN_PASSWORD", "private-startup-password")

	for _, format := range []string{"yaml", "env"} {
		path := filepath.Join(t.TempDir(), "sample."+format)
		require.NoError(
			t,
			execute(
				[]string{"config", "create", "-format", format, "-out", path},
			),
		)

		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NotEmpty(t, data)
		require.NotContains(t, string(data), "private-startup-password")
	}
}
