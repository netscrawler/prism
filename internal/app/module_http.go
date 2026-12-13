package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	apihttp "support_bot/internal/api/http"
	apihandlers "support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/config"
	"support_bot/internal/metrics"
	"support_bot/internal/postgres"
	reportsvc "support_bot/internal/service"

	"go.uber.org/fx"
)

var httpModule = fx.Module(
	"http",
	fx.Provide(newReportHandler, newAuthDeps, newHTTPServer, newMetricsServer),
)

func newReportHandler(
	reportGenSvc *reportsvc.Report,
	log *slog.Logger,
) *apihandlers.Handler {
	return apihandlers.NewHandler(reportGenSvc, log)
}

type authDeps struct {
	fx.Out

	Handler  *apihandlers.AuthHandler
	Users    *apihandlers.UsersHandler
	Groups   *apihandlers.GroupsHandler
	Sessions *auth.Sessions
	Limiter  *auth.RateLimiter
	Trusted  []netip.Prefix
}

func newAuthDeps(
	cfg *config.Config,
	db *postgres.DB,
	log *slog.Logger,
	lc fx.Lifecycle,
) (authDeps, error) {
	trusted, err := auth.ParseTrusted(cfg.LK.TrustedProxies)
	if err != nil {
		return authDeps{}, fmt.Errorf("parse trusted proxies: %w", err)
	}

	// LDAP подключается только при наличии секции, локальный вход остаётся доступным.
	login := auth.NewLogin(db.GetConn())
	admin := auth.NewAdmin(db.GetConn())

	if cfg.LK.LDAP != nil {
		directory, err := ldap.New(*cfg.LK.LDAP)
		if err != nil {
			return authDeps{}, fmt.Errorf("configure LDAP: %w", err)
		}

		login.SetDirectory(directory)
		admin.SetLDAPMappingDirectory(directory)

		if cfg.LK.Enabled {
			registerLDAPSync(lc, auth.NewLDAPSync(db.GetConn(), directory), log)
		}
	}

	rl := auth.NewRateLimiter(20, time.Minute)
	sessions := auth.NewSessions(db.GetConn())
	ctx, cancel := context.WithCancel(context.Background())

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go rl.Run(ctx)
			go sessions.RunTokenCleanup(ctx, log)

			return nil
		},
		OnStop: func(context.Context) error {
			cancel()

			return nil
		},
	})

	return authDeps{
		Handler: apihandlers.NewAuthHandler(
			login,
			sessions,
			trusted,
			cfg.LK.PublicOrigin,
			cfg.LK.CookieSecure,
			cfg.HTTP.MaxBodyBytes,
			log,
		),
		Users: apihandlers.NewUsersHandler(
			admin, sessions, cfg.HTTP.MaxBodyBytes, log,
		),
		Groups: apihandlers.NewGroupsHandler(
			auth.NewGroups(db.GetConn()), cfg.HTTP.MaxBodyBytes, log,
		),
		Sessions: sessions,
		Limiter:  rl,
		Trusted:  trusted,
	}, nil
}

// registerLDAPSync останавливает фоновую проверку перед закрытием пула.
func registerLDAPSync(
	lc fx.Lifecycle,
	syncer *auth.LDAPSync,
	log *slog.Logger,
) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)

				syncer.Run(ctx, log)
			}()

			return nil
		},
		OnStop: func(stop context.Context) error {
			cancel()

			select {
			case <-done:
				return nil
			case <-stop.Done():
				return stop.Err()
			}
		},
	})
}

func newHTTPServer(
	cfg *config.Config,
	reportHandler *apihandlers.Handler,
	authHandler *apihandlers.AuthHandler,
	usersHandler *apihandlers.UsersHandler,
	groupsHandler *apihandlers.GroupsHandler,
	sessions *auth.Sessions,
	rl *auth.RateLimiter,
	trusted []netip.Prefix,
	log *slog.Logger,
	lc fx.Lifecycle,
) *apihttp.Server {
	httpSrv := apihttp.New(
		&cfg.HTTP, &cfg.LK, reportHandler,
		apihttp.LKDeps{
			Auth:     authHandler,
			Users:    usersHandler,
			Groups:   groupsHandler,
			Sessions: sessions,
			Limiter:  rl,
			Trusted:  trusted,
		},
		log,
	)

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			httpSrv.Start()

			return nil
		},
		OnStop: httpSrv.Shutdown,
	})

	return httpSrv
}

func newMetricsServer(
	cfg *config.Config,
	db *postgres.DB,
	log *slog.Logger,
	lc fx.Lifecycle,
) *metrics.Server {
	if !cfg.Metrics.Enabled {
		return nil
	}

	metrics.RegisterPool(db.GetConn().Stat)

	srv := metrics.NewServer(cfg.Metrics.Addr, db.GetConn().Ping, log)

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			srv.Start()

			return nil
		},
		OnStop: srv.Shutdown,
	})

	return srv
}
