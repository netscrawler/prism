package main

import (
	"os"
	"path/filepath"
	"testing"

	"prism/internal/config"

	"github.com/joho/godotenv"
	"github.com/stretchr/testify/require"
)

// TestValidateExampleConfig проверяет пример конфигурации командой config validate.
func TestValidateExampleConfig(t *testing.T) {
	path := filepath.Join("..", "..", "config", "config.example.yaml")
	require.FileExists(t, path)
	t.Setenv("PRISM_CONFIG_PATH", path)
	require.NoError(t, execute([]string{"config", "validate"}))
	t.Setenv("PRISM_CONFIG_PATH", "missing.yaml")
	require.ErrorContains(
		t,
		execute([]string{"config", "update"}),
		"config path is required",
	)
	require.ErrorContains(
		t,
		execute([]string{"config", "validate"}),
		"load config",
	)
	require.NoError(t, execute([]string{"config", "validate", "-config", path}))
}

// TestCreateEnv проверяет повторную загрузку примера, созданного CLI.
func TestCreateEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.env")
	require.NoError(
		t,
		execute([]string{"config", "create", "-format", "env", "-out", path}),
	)

	env, err := godotenv.Read(path)
	require.NoError(t, err)
	require.Equal(t, "prism", env["PRISM_DATABASE_NAME"])
	require.Empty(t, env["PRISM_TELEGRAM_TOKEN"])
	require.Empty(t, env["PRISM_MAX_TOKEN"])

	for key := range env {
		require.Regexp(t, "^PRISM_[A-Z_]+$", key)
		require.NotContains(t, key, "PRISM_PRISM_")
		// cleanenv загружает явный файл в окружение процесса.
		t.Setenv(key, "")
	}

	cfg, err := config.Load(path)
	require.NoError(t, err)
	require.Equal(t, "prism", cfg.Database.Name)
	require.NoError(t, cfg.Validate())
}

func TestUpdateEnv(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.env")
	update := []string{"config", "update", "-config", path}

	const input = "PRISM_DATABASE_NAME=existing\n" +
		"PRISM_DATABASE_PASSWORD='01 #pass'\nPRISM_LOG_OUTPUT=stdout,stderr\n"

	require.NoError(t, os.WriteFile(path, []byte(input), 0o600))
	t.Setenv("PRISM_DATABASE_NAME", "")
	t.Setenv("PRISM_DATABASE_PASSWORD", "")
	t.Setenv("PRISM_LOG_OUTPUT", "")
	require.NoError(t, execute(update))

	env, err := godotenv.Read(path)
	require.NoError(t, err)
	require.Equal(t, "existing", env["PRISM_DATABASE_NAME"])
	require.Equal(t, "01 #pass", env["PRISM_DATABASE_PASSWORD"])
	require.Equal(t, "stdout,stderr", env["PRISM_LOG_OUTPUT"])

	const trailing = "PRISM_DATABASE_PASSWORD=abc\\\n"

	require.NoError(t, os.WriteFile(path, []byte(trailing), 0o600))
	require.NoError(t, execute(update))

	env, err = godotenv.Read(path)
	require.NoError(t, err)
	require.Equal(t, "abc\\", env["PRISM_DATABASE_PASSWORD"])
}

func TestUpdateEnvRefusesDataLoss(t *testing.T) {
	for key, value := range map[string]string{
		"DATABASE_NAME":           "existing",
		"PRISM_IMAGE_TAG":         "v1",
		"PRISM_DATABASE_PASSWORD": "private value\\",
	} {
		t.Run(key, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "sample.env")
			input := key + "=" + value + "\n"
			t.Setenv(key, "")
			require.NoError(t, os.WriteFile(path, []byte(input), 0o600))

			err := execute([]string{"config", "update", "-config", path})
			require.Error(t, err)
			require.NotContains(t, err.Error(), value)

			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.Equal(t, input, string(data))
		})
	}
}

// TestMarshalConfigKeepsRealSecrets проверяет сохранение секретов при экспорте конфигурации.
func TestMarshalConfigKeepsRealSecrets(t *testing.T) {
	cfg := config.Default()

	cfg.TgBot.TelegramToken = "tg-real-token"
	cfg.TgBot.Proxy = "http://user:real-pass@proxy:81"
	cfg.Database.Password = "db-real-pass"

	for _, format := range []string{"yaml", "env"} {
		out, err := marshalConfig(cfg, format)
		require.NoError(t, err)
		require.Contains(t, out, "tg-real-token", format)
		require.Contains(t, out, "real-pass", format)
		require.NotContains(t, out, "***", format)

		require.Contains(t, out, "db-real-pass", format)
	}
}
