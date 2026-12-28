package app

import (
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"prism/internal/config"
	"prism/internal/postgres"
	"prism/internal/store"
	"prism/internal/web"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// Граф зависимостей fx собирается без запуска конструкторов.
func TestModuleGraph(t *testing.T) {
	t.Parallel()

	if err := fx.ValidateApp(
		Module,
		fx.Supply(&config.Config{}, slog.Default()),
	); err != nil {
		t.Fatal(err)
	}
}

func TestWebDeps(t *testing.T) {
	t.Parallel()

	directory := &web.LDAPConfig{
		Mode: "ldaps", Servers: []string{"ldap.example.test:636"},
		BaseDN: "dc=example,dc=test", BindDN: "cn=reader,dc=example,dc=test",
		BindPassword: "test",
	}
	for _, tc := range []struct {
		name    string
		enabled bool
		ldap    *web.LDAPConfig
	}{
		{name: "local", enabled: true},
		{name: "directory", enabled: true, ldap: directory},
		{name: "web disabled", ldap: directory},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			cfg := &config.Config{Web: web.Config{
				Enabled:        tc.enabled,
				LDAP:           tc.ldap,
				TrustedProxies: []string{"192.0.2.0/24"},
			}}

			deps, sessions, syncer, err := newWebDeps(
				cfg,
				&postgres.DB{},
				nil,
				nil,
				nil,
				nil,
				nil,
				slog.Default(),
				fxtest.NewLifecycle(t),
				time.UTC,
				nil,
				nil,
				store.RunSnapshots{},
			)
			require.NoError(t, err)
			require.NotNil(t, sessions)
			require.Same(t, sessions, deps.Sessions)
			require.Equal(t, tc.enabled && tc.ldap != nil, syncer != nil)
			require.NotNil(t, deps.Limiter)
			require.Equal(
				t,
				[]netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")},
				deps.Trusted,
			)
		})
	}
}
