package app

import (
	"log/slog"
	"testing"

	"prism/internal/config"
	"prism/internal/integration"
	"prism/internal/testpostgres"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx/fxtest"
)

func TestIntegrationBootstrap(t *testing.T) {
	ctx := t.Context()
	pool := testpostgres.NewPool(t, "../../migrations/init.sql")
	t.Setenv(bootstrapPasswordEnv, "first admin password")
	require.NoError(t, bootstrapAdmin(ctx, pool, true))

	service := integration.New(pool, nil)
	cfg := config.Default()

	for range 2 {
		lc := fxtest.NewLifecycle(t)
		clients := newDeliveryClients(
			ctx,
			cfg,
			service,
			slog.Default(),
			lc,
		)
		require.NoError(t, clients.start(ctx))
		lc.RequireStart().RequireStop()

		for _, channel := range []string{"smtp", "smb"} {
			state, err := service.Get(ctx, channel)
			require.NoError(t, err)
			require.False(t, state.Active.Enabled)
			require.Nil(t, state.Pending)
			require.Empty(t, state.ErrorCode)
		}

		cfg.SMTP.Host = "invalid"
		cfg.SMB.Active = true
	}
}
