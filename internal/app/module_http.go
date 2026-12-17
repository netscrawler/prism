package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"time"

	"support_bot/internal/alert"
	apihttp "support_bot/internal/api/http"
	apihandlers "support_bot/internal/api/http/handlers"
	"support_bot/internal/artifact"
	"support_bot/internal/auth"
	"support_bot/internal/auth/ldap"
	"support_bot/internal/cleanup"
	"support_bot/internal/config"
	"support_bot/internal/connection"
	"support_bot/internal/db/sqlcgen"
	"support_bot/internal/deps"
	"support_bot/internal/metrics"
	"support_bot/internal/pkg/secret"
	"support_bot/internal/postgres"
	"support_bot/internal/runqueue"
	reportsvc "support_bot/internal/service"
	"support_bot/internal/shareddelivery"
	"support_bot/internal/sheduler"
	"support_bot/internal/status"
	"support_bot/internal/store"

	"go.uber.org/fx"
)

// httpModule регистрирует зависимости этого компонента в контейнере приложения.
var httpModule = fx.Module(
	"http",
	fx.Provide(
		newReportHandler,
		newRunsHandler,
		newScriptsHandler,
		newAuthDeps,
		newHTTPServer,
		newMetricsServer,
	),
)

func newScriptsHandler(
	cfg *config.Config,
	db *postgres.DB,
	log *slog.Logger,
) *apihandlers.ScriptsHandler {
	return apihandlers.NewScriptsHandler(
		reportsvc.NewScriptManager(
			db.GetConn(),
			log,
		),
		cfg.HTTP.MaxBodyBytes,
		log,
	)
}

func newRunsHandler(
	pool *postgres.DB,
	queue *runqueue.Queue,
	executor *runqueue.Executor,
	snapshots store.RunSnapshots,
	journal *store.RunStore,
	artifacts *artifact.Store,
	log *slog.Logger,
) *apihandlers.RunsHandler {
	return apihandlers.NewRunsHandler(
		reportsvc.NewRunAdmission(
			pool.GetConn(),
			queue,
			executor.Ready,
			snapshots,
			log,
		),
		journal,
		artifacts,
		log,
	)
}

// newReportHandler создаёт HTTP-обработчик запуска отчётов.
func newReportHandler(
	reportGenSvc *reportsvc.Report,
	log *slog.Logger,
) *apihandlers.Handler {
	return apihandlers.NewHandler(reportGenSvc, log)
}

// authDeps передаёт HTTP-обработчики и зависимости аутентификации через fx.
type authDeps struct {
	// Out помечает структуру как набор результатов конструктора fx.
	fx.Out

	// Handler обрабатывает HTTP-запросы к отчётам.
	Handler *apihandlers.AuthHandler
	// Users управляет учётными записями.
	Users *apihandlers.UsersHandler
	// Groups управляет группами пользователей.
	Groups *apihandlers.GroupsHandler
	// Connections управляет подключениями источников.
	Connections *apihandlers.ConnectionsHandler
	// Secrets обслуживает метаданные и запись секретов HTTP-источников.
	Secrets *apihandlers.SecretsHandler
	// Reports обслуживает чтение отчётов в личном кабинете.
	Reports *apihandlers.ReportsHandler
	// SharedEntities обслуживает справочники доставки и расписания.
	SharedEntities *apihandlers.SharedEntitiesHandler
	// AlertRules обслуживает правила алертов.
	AlertRules *apihandlers.AlertRulesHandler
	// EditorContracts обслуживает контракты редактора отчётов.
	EditorContracts *apihandlers.EditorContractsHandler
	// Sessions управляет сеансами входа.
	Sessions *auth.Sessions
	// LDAPSync сверяет активные LDAP-учётки при включённом каталоге.
	LDAPSync *auth.LDAPSync
	// Limiter ограничивает частоту попыток входа.
	Limiter *auth.RateLimiter
	// Trusted определяет доверенные прокси HTTP-сервера.
	Trusted []netip.Prefix
}

type statusDeps struct {
	fx.In

	Version  status.BuildVersion `optional:"true"`
	Executor *runqueue.Executor
	LDAPSync *auth.LDAPSync
	Cleanup  *cleanup.Scheduler
}

// newAuthDeps создаёт сервисы входа и HTTP-обработчики пользователей и групп.
func newAuthDeps(
	cfg *config.Config,
	db *postgres.DB,
	artifacts *artifact.Store,
	sources *connection.Source,
	secrets *store.SecretStore,
	cipher *secret.Cipher,
	log *slog.Logger,
	lc fx.Lifecycle,
	location *time.Location,
) (authDeps, error) {
	trusted, err := auth.ParseTrusted(cfg.Web.TrustedProxies)
	if err != nil {
		return authDeps{}, fmt.Errorf("parse trusted proxies: %w", err)
	}

	// LDAP подключается только при наличии секции, локальный вход остаётся доступным.
	login := auth.NewLogin(db.GetConn())
	admin := auth.NewAdmin(db.GetConn())

	var ldapSync *auth.LDAPSync

	if cfg.Web.LDAP != nil {
		directory, err := ldap.New(*cfg.Web.LDAP)
		if err != nil {
			return authDeps{}, fmt.Errorf("configure LDAP: %w", err)
		}

		login.SetDirectory(directory)
		admin.SetLDAPMappingDirectory(directory)

		if cfg.Web.Enabled {
			ldapSync = auth.NewLDAPSync(db.GetConn(), directory)
			registerLDAPSync(lc, ldapSync, log)
		}
	}

	rl := auth.NewRateLimiter(20, time.Minute)
	checkLimiter := auth.NewConnectionCheckLimiter()
	sessions := auth.NewSessions(db.GetConn())
	ctx, cancel := context.WithCancel(context.Background())

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go rl.Run(ctx)
			go checkLimiter.Run(ctx)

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
			cfg.Web.PublicOrigin,
			cfg.Web.CookieSecure,
			cfg.HTTP.MaxBodyBytes,
			log,
		),
		Users: apihandlers.NewUsersHandler(
			admin, sessions, cfg.HTTP.MaxBodyBytes, log,
		),
		Groups: apihandlers.NewGroupsHandler(
			auth.NewGroups(db.GetConn()), cfg.HTTP.MaxBodyBytes, log,
		),
		Connections: apihandlers.NewConnectionsHandler(
			connection.NewService(
				sources,
				db.GetConn(),
				deps.NewConnectionUsageFinder,
			),
			checkLimiter,
			cfg.HTTP.MaxBodyBytes,
			log,
		),
		Secrets: apihandlers.NewSecretsHandler(
			secrets,
			reportsvc.NewSecretWriter(db.GetConn(), cipher),
			cfg.HTTP.MaxBodyBytes,
			log,
		),
		Reports: apihandlers.NewReportsHandler(
			reportsvc.NewReportReader(db.GetConn()),
			reportsvc.NewReportWriter(db.GetConn(), log),
			artifacts,
			log,
		),
		SharedEntities: apihandlers.NewSharedEntitiesHandler(
			shareddelivery.NewStore(db.GetConn()),
			cfg.HTTP.MaxBodyBytes,
			log,
			location,
		),
		AlertRules: apihandlers.NewAlertRulesHandler(
			alert.NewRuleStore(db.GetConn(), log), cfg.HTTP.MaxBodyBytes, log,
		),
		EditorContracts: apihandlers.NewEditorContractsHandler(
			sources,
			sqlcgen.New(db.GetConn()),
			log,
		),
		Sessions: sessions,
		LDAPSync: ldapSync,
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

// newHTTPServer создаёт HTTP-сервер с маршрутизатором API и аутентификацией.
func newHTTPServer(
	cfg *config.Config,
	db *postgres.DB,
	reportHandler *apihandlers.Handler,
	authHandler *apihandlers.AuthHandler,
	usersHandler *apihandlers.UsersHandler,
	groupsHandler *apihandlers.GroupsHandler,
	connectionsHandler *apihandlers.ConnectionsHandler,
	secretsHandler *apihandlers.SecretsHandler,
	scriptsHandler *apihandlers.ScriptsHandler,
	reportsHandler *apihandlers.ReportsHandler,
	runsHandler *apihandlers.RunsHandler,
	editorContractsHandler *apihandlers.EditorContractsHandler,
	sharedEntitiesHandler *apihandlers.SharedEntitiesHandler,
	alertRulesHandler *apihandlers.AlertRulesHandler,
	sessions *auth.Sessions,
	rl *auth.RateLimiter,
	trusted []netip.Prefix,
	log *slog.Logger,
	lc fx.Lifecycle,
	diagnostics statusDeps,
) *apihttp.Server {
	httpSrv := apihttp.New(
		&cfg.HTTP, &cfg.Web, reportHandler,
		apihttp.WebDeps{
			Auth:  authHandler,
			Users: usersHandler,
			SystemStatus: apihandlers.SystemStatus(
				status.New(
					db.GetConn(), diagnostics.Version, diagnostics.LDAPSync,
					diagnostics.Executor.Ready, diagnostics.Cleanup,
				),
				log,
			),
			Audit: apihandlers.NewAuditHandler(
				sqlcgen.New(db.GetConn()),
				cfg.Retention.Audit,
				log,
			),
			Groups:          groupsHandler,
			Connections:     connectionsHandler,
			Secrets:         secretsHandler,
			Scripts:         scriptsHandler,
			Reports:         reportsHandler,
			Runs:            runsHandler,
			EditorContracts: editorContractsHandler,
			SharedEntities:  sharedEntitiesHandler,
			AlertRules:      alertRulesHandler,
			Sessions:        sessions,
			Limiter:         rl,
			Trusted:         trusted,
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
