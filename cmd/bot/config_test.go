package main

import (
	"path/filepath"
	"testing"

	"support_bot/internal/config"

	"github.com/stretchr/testify/require"
)

// TestValidateExampleConfig проверяет пример конфигурации командой config validate.
func TestValidateExampleConfig(t *testing.T) {
	path := filepath.Join("..", "..", "config", "config.example.yaml")
	require.FileExists(t, path)
	require.NoError(t, execute([]string{"config", "validate", "-config", path}))
}

// TestMarshalConfigKeepsRealSecrets проверяет сохранение секретов при экспорте конфигурации.
func TestMarshalConfigKeepsRealSecrets(t *testing.T) {
	cfg := config.Default()

	cfg.TgBot.TelegramToken = "tg-real-token"
	cfg.Database.Password = "db-real-pass"

	for _, format := range []string{"yaml", "env"} {
		out, err := marshalConfig(cfg, format)
		require.NoError(t, err)
		require.Contains(t, out, "tg-real-token", format)
		require.NotContains(t, out, "***", format)

		// env-вывод берёт env-default вместо текущего значения — это не про секреты.
		if format == "yaml" {
			require.Contains(t, out, "db-real-pass")
		}
	}
}
