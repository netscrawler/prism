// Package lk_test проверяет конфигурацию личного кабинета через публичный API.
package lk_test

import (
	"testing"

	"support_bot/internal/lk"

	"github.com/stretchr/testify/require"
)

// TestConfigValidate проверяет проверку настроек личного кабинета.
func TestConfigValidate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		// name задаёт название тестового сценария.
		name string
		// cfg содержит настройки сервиса.
		cfg lk.Config
		// wantErr задаёт ожидаемую ошибку.
		wantErr string
	}{
		{
			name: "выключен с мусором",
			cfg:  lk.Config{PublicOrigin: "::", TrustedProxies: []string{"x"}},
		},
		{
			name:    "включён без origin",
			cfg:     lk.Config{Enabled: true},
			wantErr: "lk.public_origin: not set",
		},
		{
			name:    "origin с путём",
			cfg:     lk.Config{Enabled: true, PublicOrigin: "https://a.b/lk"},
			wantErr: "lk.public_origin",
		},
		{
			name:    "origin без схемы",
			cfg:     lk.Config{Enabled: true, PublicOrigin: "lk.example.com"},
			wantErr: "lk.public_origin",
		},
		{
			name:    "origin ftp",
			cfg:     lk.Config{Enabled: true, PublicOrigin: "ftp://a.b"},
			wantErr: "lk.public_origin",
		},
		{
			name: "https ok",
			cfg: lk.Config{
				Enabled:      true,
				PublicOrigin: "https://lk.example.com",
			},
		},
		{
			name: "http localhost ok",
			cfg: lk.Config{
				Enabled:      true,
				PublicOrigin: "http://localhost:8080",
			},
		},
		{
			name: "плохой CIDR",
			cfg: lk.Config{
				Enabled:        true,
				PublicOrigin:   "https://a.b",
				TrustedProxies: []string{"10.0.0.0/33"},
			},
			wantErr: `lk.trusted_proxies[0]: invalid CIDR "10.0.0.0/33"`,
		},
		{
			name: "CIDR ok",
			cfg: lk.Config{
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
