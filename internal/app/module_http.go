package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"prism/internal/alert"
	apihttp "prism/internal/api/http"
	apihandlers "prism/internal/api/http/handlers"
	"prism/internal/artifact"
	"prism/internal/auth"
	"prism/internal/auth/ldap"
	"prism/internal/cleanup"
	"prism/internal/config"
	"prism/internal/connection"
	"prism/internal/db/sqlcgen"
	"prism/internal/deps"
	"prism/internal/exploration"
	"prism/internal/export/browser"
	"prism/internal/integration"
	"prism/internal/metrics"
	"prism/internal/pkg/secret"
	"prism/internal/postgres"
	"prism/internal/runqueue"
	reportsvc "prism/internal/service"
	"prism/internal/shareddelivery"
	"prism/internal/sheduler"
	"prism/internal/status"
	"prism/internal/store"
	tgbot "prism/internal/tg_bot"

	"go.uber.org/fx"
)

// httpModule регистрирует зависимости этого компонента в контейнере приложения.
var httpModule = fx.Module(
	"http",
	fx.Provide(
		apihandlers.NewRunsHandler,
		func(db *postgres.DB, log *slog.Logger, datasets *reportsvc.DatasetManager, chromium *browser.Pool) *reportsvc.DashboardManager {
			return reportsvc.NewDashboardManager(
				db.GetConn(),
				log,
				datasets,
				chromium,
			)
		},
		newWebDeps,
		newHTTPServer,
		newMetricsServer,
	),
)

type statusDeps struct {
	fx.In

	Version  status.BuildVersion `optional:"true"`
	Executor *runqueue.Executor
	LDAPSync *auth.LDAPSync
	Cleanup  *cleanup.Scheduler
}

// newWebDeps создаёт обработчики ЛК и общие с Telegram и очисткой сессии.
// Запуски и диагностика зависят от этих сессий, их подключает newHTTPServer.
func newWebDeps(
	cfg *config.Config,
	db *postgres.DB,
	artifacts *artifact.Store,
	sources *connection.Source,
	secrets *store.SecretStore,
	cipher *secret.Cipher,
	integrations *integration.Service,
	log *slog.Logger,
	lc fx.Lifecycle,
	location *time.Location,
	forum *tgbot.TopicBot,
	datasets *reportsvc.DatasetManager,
	dashboards *reportsvc.DashboardManager,
) (apihttp.WebDeps, *auth.Sessions, *auth.LDAPSync, error) {
	trusted, err := auth.ParseTrusted(cfg.Web.TrustedProxies)
	if err != nil {
		return apihttp.WebDeps{}, nil, nil, fmt.Errorf(
			"parse trusted proxies: %w",
			err,
		)
	}

	// LDAP подключается только при наличии секции, локальный вход остаётся доступным.
	pool := db.GetConn()
	login := auth.NewLogin(pool)
	admin := auth.NewAdmin(pool)

	var ldapSync *auth.LDAPSync

	if cfg.Web.LDAP != nil {
		directory, err := ldap.New(*cfg.Web.LDAP)
		if err != nil {
			return apihttp.WebDeps{}, nil, nil, fmt.Errorf(
				"configure LDAP: %w",
				err,
			)
		}

		login.SetDirectory(directory)
		admin.SetLDAPMappingDirectory(directory)

		if cfg.Web.Enabled {
			ldapSync = auth.NewLDAPSync(pool, directory)
			registerLDAPSync(lc, ldapSync, log)
		}
	}

	rl := auth.NewRateLimiter(20, time.Minute)
	checkLimiter := auth.NewConnectionCheckLimiter()
	history := exploration.History{Pool: pool, RunRetention: cfg.Runs.Retention}
	storage := exploration.Storage{Pool: pool}
	limits := auth.NewExplorationLimits(pool)
	research := exploration.NewSessions(
		limits.Effective,
		cfg.ExplorationIdleTimeout,
		log,
	)
	sessions := auth.NewSessions(pool)
	ctx, cancel := context.WithCancel(context.Background())

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go rl.Run(ctx)
			go checkLimiter.Run(ctx)
			go history.Run(ctx, log)

			return nil
		},
		OnStop: func(context.Context) error {
			cancel()

			return research.Close()
		},
	})

	maxBody := cfg.HTTP.MaxBodyBytes
	queries := sqlcgen.New(pool)

	secretWriter := reportsvc.NewSecretWriter(pool, cipher)
	connections := connection.NewService(
		sources,
		pool,
		deps.NewConnectionUsageFinder,
	)

	connections.Credentials = secretWriter

	return apihttp.WebDeps{
		Auth: apihandlers.NewAuthHandler(
			login,
			sessions,
			trusted,
			cfg.Web.PublicOrigin,
			cfg.ReportTimezone,
			cfg.Web.CookieSecure,
			maxBody,
			log,
		),
		Users: apihandlers.NewUsersHandler(
			admin, sessions, maxBody, log,
		),
		Integrations: apihandlers.Integrations(
			integrations,
			maxBody,
			log,
		),
		Explorations: apihandlers.NewExplorationsHandler(storage, log),
		ExplorationSessions: apihandlers.ExplorationSessions(
			research,
			history,
			log,
		),
		ExplorationHistory: apihandlers.ExplorationHistory(history, log),
		ExplorationCatalog: apihandlers.ExplorationCatalog(
			queries,
			sources,
			log,
		),
		ExecuteExploration: apihandlers.ExecuteExploration(
			research,
			history,
			storage,
			sources,
			cipher,
			datasets,
			dashboards,
			artifacts,
			maxBody,
			log,
		),
		ExplorationLimits: apihandlers.ExplorationLimits(
			limits, maxBody, log,
		),
		Audit: apihandlers.NewAuditHandler(
			queries,
			cfg.Retention.Audit,
			log,
		),
		Groups: apihandlers.NewGroupsHandler(
			auth.NewGroups(pool), maxBody, log,
		),
		Sources: sources,
		Connections: apihandlers.NewConnectionsHandler(
			connections,
			checkLimiter,
			maxBody,
			log,
		),
		Secrets: apihandlers.NewSecretsHandler(
			secrets,
			secretWriter,
			maxBody,
			log,
		),
		Scripts: apihandlers.NewScriptsHandler(
			reportsvc.NewScriptManager(pool, log), maxBody, log,
		),
		Dashboards: apihandlers.NewDashboardsHandler(
			dashboards,
			log,
		),
		Datasets: apihandlers.NewDatasetsHandler(datasets, log),
		Reports: apihandlers.NewReportsHandler(
			reportsvc.NewReportReader(pool),
			reportsvc.NewReportWriter(pool, log),
			artifacts,
			log,
		),
		SharedEntities: apihandlers.NewSharedEntitiesHandler(
			shareddelivery.NewStore(pool),
			maxBody,
			log,
			location,
			forum,
		),
		AlertRules: apihandlers.NewAlertRulesHandler(
			alert.NewRuleStore(
				pool,
				log,
				dashboards.ValidateAlertColumn,
			),
			maxBody,
			log,
		),
		EditorContracts: apihandlers.NewEditorContractsHandler(queries, log),
		Sessions:        sessions,
		Limiter:         rl,
		Trusted:         trusted,
	}, sessions, ldapSync, nil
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

// newHTTPServer создаёт HTTP-сервер с маршрутизатором API и аутентификацией.
func newHTTPServer(
	cfg *config.Config,
	db *postgres.DB,
	reportGenSvc *reportsvc.Report,
	web apihttp.WebDeps,
	runs *apihandlers.RunsHandler,
	log *slog.Logger,
	diagnostics statusDeps,
) *apihttp.Server {
	web.Runs = runs
	web.SystemStatus = apihandlers.SystemStatus(
		status.New(
			db.GetConn(), diagnostics.Version, diagnostics.LDAPSync,
			diagnostics.Executor.Ready, diagnostics.Cleanup,
		),
		log,
	)

	return apihttp.New(
		&cfg.HTTP,
		&cfg.Web,
		apihandlers.NewHandler(reportGenSvc, log),
		web,
		log,
	)
}

// newMetricsServer создаёт отдельный HTTP-сервер метрик.
func newMetricsServer(
	cfg *config.Config,
	db *postgres.DB,
	sources *connection.Source,
	log *slog.Logger,
	lc fx.Lifecycle,
	scheduler *sheduler.Sheduler,
	executor *runqueue.Executor,
	cleanups *cleanup.Scheduler,
) *metrics.Server {
	if !cfg.Metrics.Enabled {
		return nil
	}

	metrics.RegisterPool(db.GetConn().Stat)
	metrics.RegisterConnections(sources)
	metrics.RegisterRunQueue(sqlcgen.New(db.GetConn()))
	metrics.RegisterCleanup(cleanups)

	if cfg.Storage.Path != "" {
		metrics.RegisterArtifactStorage(sqlcgen.New(db.GetConn()))
	}

	srv := metrics.NewServer(cfg.Metrics.Addr, func(ctx context.Context) error {
		return checkReadiness(
			ctx,
			db.GetConn(),
			cfg.Storage.Path,
			executor.Ready(),
			scheduler.Ready(),
		)
	}, log)

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			srv.Start()

			return nil
		},
		OnStop: srv.Shutdown,
	})

	return srv
}
