// Package web_test проверяет конфигурацию личного кабинета через публичный API.
package web_test

import (
	"testing"

	"support_bot/internal/web"

	"github.com/stretchr/testify/require"
)

// TestConfigValidate проверяет проверку настроек личного кабинета.
func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name задаёт название тестового сценария.
		name string
		// cfg содержит настройки сервиса.
		cfg web.Config
		// wantErr задаёт ожидаемую ошибку.
		wantErr string
	}{
		{
			name: "выключен с мусором",
			cfg:  web.Config{PublicOrigin: "::", TrustedProxies: []string{"x"}},
		},
		{
			name:    "включён без origin",
			cfg:     web.Config{Enabled: true},
			wantErr: "web.public_origin: not set",
		},
		{
			name: "origin с путём",
			cfg: web.Config{
				Enabled:      true,
				PublicOrigin: "https://a.b/path",
			},
			wantErr: "web.public_origin",
		},
		{
			name:    "origin без схемы",
			cfg:     web.Config{Enabled: true, PublicOrigin: "web.example.com"},
			wantErr: "web.public_origin",
		},
		{
			name:    "origin ftp",
			cfg:     web.Config{Enabled: true, PublicOrigin: "ftp://a.b"},
			wantErr: "web.public_origin",
		},
		{
			name: "https ok",
			cfg: web.Config{
				Enabled:      true,
				PublicOrigin: "https://web.example.com",
			},
		},
		{
			name: "http localhost ok",
			cfg: web.Config{
				Enabled:      true,
				PublicOrigin: "http://localhost:8080",
			},
		},
		{
			name: "плохой CIDR",
			cfg: web.Config{
				Enabled:        true,
				PublicOrigin:   "https://a.b",
				TrustedProxies: []string{"10.0.0.0/33"},
			},
			wantErr: `web.trusted_proxies[0]: invalid CIDR "10.0.0.0/33"`,
		},
		{
			name: "CIDR ok",
			cfg: web.Config{
				Enabled:        true,
				PublicOrigin:   "https://a.b",
				TrustedProxies: []string{"10.0.0.0/8", "::1/128"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := tt.cfg.Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)

				return
			}

			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}
