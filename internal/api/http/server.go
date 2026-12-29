package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"

	openapi "prism/api"
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/auth"
	"prism/internal/connection"
	"prism/internal/pkg/httplib"
	"prism/internal/shareddelivery"
	"prism/internal/web"
)

// Server объединяет HTTP-сервер, маршруты и конфигурацию.
type Server struct {
	// srv HTTP-сервер, обслуживающий запросы.
	srv *http.Server
	// router маршрутизатор HTTP-запросов.
	router *httplib.Router
	// perms маршрутизатор с проверкой разрешений.
	perms *common.PermRouter

	// cfg конфигурация HTTP-сервера.
	cfg *Config
	// log журнал событий обработчика.
	log *slog.Logger
}

// WebDeps — зависимости маршрутов личного кабинета.
type WebDeps struct {
	// Auth обработчик входа и сессионных операций.
	Auth *handlers.AuthHandler
	// Users обработчик управления учётными записями.
	Users *handlers.UsersHandler
	// Audit обработчик чтения журнала аудита.
	Audit *handlers.AuditHandler
	// SystemStatus обработчик системной диагностики.
	SystemStatus http.HandlerFunc
	// Integrations обслуживает настройки интеграций.
	Integrations http.HandlerFunc
	// Explorations хранит конфигурацию, версии и права исследований.
	Explorations *handlers.ExplorationsHandler
	// ExplorationSessions управляет личными сессиями DuckDB.
	ExplorationSessions http.HandlerFunc
	// ExecuteExploration читает источник в личную сессию.
	ExecuteExploration http.HandlerFunc
	// ExplorationHistory выдаёт личный журнал и сохранённые результаты.
	ExplorationHistory http.HandlerFunc
	// ExplorationCatalog выдаёт метаданные подключённой базы.
	ExplorationCatalog http.HandlerFunc
	// ExplorationLimits управляет лимитами исследования данных.
	ExplorationLimits http.HandlerFunc
	// Groups группы доступа пользователя.
	Groups *handlers.GroupsHandler
	// Sources разрешает имена подключений редактора.
	Sources connection.Provider
	// Connections обслуживает подключения источников.
	Connections *handlers.ConnectionsHandler
	// Secrets обслуживает метаданные и запись секретов HTTP-источников.
	Secrets *handlers.SecretsHandler
	// Scripts обслуживает библиотеку Lua-скриптов.
	Scripts *handlers.ScriptsHandler
	// SharedEntities обслуживает справочники доставки и расписания.
	SharedEntities *handlers.SharedEntitiesHandler
	// AlertRules обслуживает правила алертов.
	AlertRules *handlers.AlertRulesHandler
	// Dashboards обслуживает самостоятельные дашборды.
	Dashboards *handlers.DashboardsHandler
	// Datasets обслуживает каталог наборов данных и управление доступом.
	Datasets *handlers.DatasetsHandler
	// Reports обслуживает чтение отчётов в личном кабинете.
	Reports *handlers.ReportsHandler
	// Runs принимает запросы на запуск отчёта.
	Runs *handlers.RunsHandler
	// EditorContracts обслуживает контракты редактора отчётов.
	EditorContracts *handlers.EditorContractsHandler
	// Sessions сервис серверных сессий.
	Sessions *auth.Sessions
	// Limiter ограничитель частоты запросов.
	Limiter *auth.RateLimiter
	// Trusted доверенные сети обратных прокси.
	Trusted []netip.Prefix
}

// New создаёт HTTP-сервер с маршрутами отчётов и личного кабинета.
func New(
	cfg *Config,
	webCfg *web.Config,
	reportHandler *handlers.Handler,
	webDeps WebDeps,
	log *slog.Logger,
) *Server {
	router := httplib.NewRouter()
	mw := middlewares.NewMiddleware(log, cfg.MaxBodyBytes)

	// Group() снимает копию текущей цепочки middleware, поэтому Use() должен
	// быть вызван до регистрации групп/роутов — иначе они получат пустую цепочку.
	router.Use(
		mw.RequestID,
		mw.RecoverMiddleware,
		mw.Metrics,
		mw.Trace,
		mw.Gzip,
		mw.LogRequest,
	)

	router.Get("/api/v1/openapi.yaml", serveOpenAPI(log))

	registerPublicRoutes(router, mw, webDeps, reportHandler, cfg.MaxBodyBytes)

	// Ресурсы и вход включаются через web.enabled. Обработчики неизвестных
	// маршрутов всегда возвращают JSON, request ID и Cache-Control: no-store.
	notFound := func(w http.ResponseWriter, r *http.Request) {
		httplib.ErrNotFound.WriteCtx(w, r)
	}

	for _, prefix := range []string{"/api/v1/auth", "/api/v1"} {
		router.Group(prefix, func(r *httplib.Router) {
			r.Use(mw.NoStore)
			r.HandleFunc("", "/", notFound)
		})
	}

	// Все маршруты входа и ресурсов, кроме login/logout, регистрируются только через
	// обёртку: право — обязательный аргумент, реестр — основа тестов матрицы.
	perms := common.NewPermRouter(router)

	// Кабинет и неизвестные адреса не передают URL и тело в журнал API.
	router.Mux().Handle("/", web.EmbeddedApp())

	// login и logout — до/вне аутентификации: Principal ещё нет,
	// право им не назначается.
	router.Group("/api/v1/auth", func(r *httplib.Router) {
		r.Use(mw.NoStore)

		r.Group("", func(r *httplib.Router) {
			// Лимитер стоит до разбора тела.
			r.Use(
				middlewares.AuthMiddleware(webDeps.Limiter, webDeps.Trusted),
				middlewares.CheckOrigin(webCfg.PublicOrigin),
			)
			r.Post("/login", webDeps.Auth.Login)
		})

		// Logout сам разбирает cookie: просроченная сессия не даёт 401.
		r.Post("/logout", webDeps.Auth.Logout)
	})

	session := []httplib.Middleware{
		middlewares.Authenticate(webDeps.Sessions, webDeps.Trusted, log),
		middlewares.RequirePasswordChange,
		middlewares.RequireSession,
		middlewares.CSRF(webCfg.PublicOrigin),
	}

	perms.Group("/api/v1/auth", func(r *common.PermRouter) {
		r.Use(mw.NoStore)
		r.Use(session...)
		r.Get("/me", auth.PermSelfManage, webDeps.Auth.Me)
		r.Get(
			"/sessions", auth.PermSelfManage, webDeps.Auth.ListSessions,
		)
		r.Delete(
			"/sessions/{session_id}",
			auth.PermSelfManage,
			webDeps.Auth.DeleteSession,
		)
		r.Get("/tokens", auth.PermSelfManage, webDeps.Auth.ListTokens)
		r.Post("/tokens", auth.PermSelfManage, webDeps.Auth.CreateToken)
		r.Post(
			"/telegram-link",
			auth.PermSelfManage,
			webDeps.Auth.IssueTelegramLinkCode,
		)
		r.Delete(
			"/telegram-link",
			auth.PermSelfManage,
			webDeps.Auth.UnlinkTelegram,
		)
		r.Delete(
			"/tokens/{token_id}",
			auth.PermSelfManage,
			webDeps.Auth.RevokeToken,
		)
		r.Post(
			"/password", auth.PermSelfManage, webDeps.Auth.ChangePassword,
		)
	})

	// Группа ресурсов: та же цепочка аутентификации, что у auth, каждый
	// маршрут — со своим правом.
	perms.Group("/api/v1", func(r *common.PermRouter) {
		r.Use(mw.NoStore)
		registerDashboardRoutes(
			r,
			webDeps.Dashboards,
			cfg.MaxBodyBytes,
			session...)
		registerExplorationRoutes(r, webDeps, cfg.MaxBodyBytes, session...)
		registerDatasetRoutes(r, webDeps.Datasets, cfg.MaxBodyBytes, session...)
		registerReportWriteRoutes(
			r,
			webDeps.Reports,
			cfg.MaxBodyBytes,
			session...)
		r.Group("", func(r *common.PermRouter) {
			r.Use(handlers.DecodeRunInput(cfg.MaxBodyBytes))
			r.Use(session...)
			r.Post(
				"/reports/{id}/runs",
				auth.PermReportsRead,
				webDeps.Runs.Create,
			)
		})
		r.Use(session...)
		registerAuditRoutes(r, webDeps.Audit)
		registerIntegrationRoutes(r, webDeps.Integrations)
		r.Get(
			"/reports/{id}/delivery-version",
			auth.PermReportsWrite,
			webDeps.Runs.DeliveryVersion,
		)
		r.Get(
			"/system/status",
			auth.PermSystemStatusRead,
			webDeps.SystemStatus,
		)
		r.Post(
			"/runs/preview",
			auth.PermReportsWrite,
			scopedEditorHandler(webDeps.Runs.Preview(cfg.MaxBodyBytes)),
		)
		r.Post(
			"/runs/{id}/preview/render",
			auth.PermReportsWrite,
			webDeps.Runs.RenderPreview(cfg.MaxBodyBytes),
		)
		r.Post(
			"/runs/test",
			auth.PermReportsWrite,
			scopedEditorHandler(webDeps.Runs.TestDraft(cfg.MaxBodyBytes)),
		)
		r.Get("/runs", auth.PermReportsRead, webDeps.Runs.List)
		r.Get(
			"/runs/filter-options",
			auth.PermReportsRead,
			webDeps.Runs.FilterOptions,
		)
		r.Get("/runs/{id}", auth.PermReportsRead, webDeps.Runs.Get)
		r.Get(
			"/runs/{id}/artifacts/{artifact_id}",
			auth.PermReportsRead,
			webDeps.Runs.DownloadArtifact,
		)
		r.Post(
			"/users/{user_id}/reset-password",
			auth.PermUsersManage,
			webDeps.Auth.ResetPassword,
		)
		r.Delete(
			"/users/{user_id}/telegram-link",
			auth.PermUsersManage,
			webDeps.Users.UnlinkTelegram,
		)
		r.Get(
			"/ldap-tombstones",
			auth.PermUsersManage,
			webDeps.Users.ListLDAPTombstones,
		)
		r.Delete(
			"/ldap-tombstones/{id}",
			auth.PermUsersManage,
			webDeps.Users.DeleteLDAPTombstone,
		)
		registerLDAPMappingRoutes(r, webDeps.Users)
		r.Get("/users", auth.PermUsersManage, webDeps.Users.List)
		r.Post("/users", auth.PermUsersManage, webDeps.Users.Create)
		r.Get(
			"/users/{user_id}",
			auth.PermUsersManage,
			webDeps.Users.Get,
		)
		r.Put(
			"/users/{user_id}",
			auth.PermUsersManage,
			webDeps.Users.Update,
		)
		r.Delete(
			"/users/{user_id}",
			auth.PermUsersManage,
			webDeps.Users.Delete,
		)
		r.Post(
			"/users/{user_id}/unlock",
			auth.PermUsersManage,
			webDeps.Users.Unlock,
		)
		r.Delete(
			"/users/{user_id}/sessions",
			auth.PermUsersManage,
			webDeps.Users.EvictSessions,
		)
		r.Get(
			"/users/{user_id}/tokens",
			auth.PermUsersManage,
			webDeps.Users.ListUserTokens,
		)
		r.Delete(
			"/users/{user_id}/tokens/{token_id}",
			auth.PermUsersManage,
			webDeps.Users.RevokeUserToken,
		)
		// Список групп доступен и editor'у (только ID и имя,
		// API-ROLE-05), ведение групп — admin.
		r.Get("/groups", auth.PermGroupsRead, webDeps.Groups.List)
		r.Post("/groups", auth.PermUsersManage, webDeps.Groups.Create)
		r.Get(
			"/groups/{group_id}",
			auth.PermUsersManage,
			webDeps.Groups.Get,
		)
		r.Get(
			"/groups/{group_id}/removal-impact",
			auth.PermUsersManage,
			webDeps.Groups.RemovalImpact,
		)
		r.Put(
			"/groups/{group_id}",
			auth.PermUsersManage,
			webDeps.Groups.Update,
		)
		r.Delete(
			"/groups/{group_id}",
			auth.PermUsersManage,
			webDeps.Groups.Delete,
		)
		registerResourceRoutes(
			r,
			webDeps,
			cfg.MaxBodyBytes,
			webCfg.PublicOrigin,
		)
		registerEditorRoutes(r, webDeps, cfg.MaxBodyBytes, log)
	})

	return &Server{
		srv: &http.Server{
			Addr:                cfg.Addr(),
			Handler:             router.Mux(),
			ReadTimeout:         cfg.ReadTimeout,
			ReadHeaderTimeout:   cfg.ReadHeaderTimeout,
			WriteTimeout:        cfg.WriteTimeout,
			IdleTimeout:         cfg.IdleTimeout,
			MaxHeaderBytes:      cfg.MaxHeaderBytes,
			MaxHeaderValueCount: cfg.MaxHeaderValueCount,
		},
		cfg:    cfg,
		router: router,
		perms:  perms,
		log:    log,
	}
}

func serveOpenAPI(log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(httplib.ContentType, "application/yaml")

		if _, err := w.Write(openapi.Spec); err != nil {
			log.Warn("write openapi spec", slog.Any("error", err))
		}
	}
}

func registerIntegrationRoutes(r *common.PermRouter, h http.HandlerFunc) {
	const path = "/integrations/{channel}"

	r.Get(path, auth.PermIntegrationsManage, h)
	r.Put(path, auth.PermIntegrationsManage, h)
	r.Post(path+"/check", auth.PermIntegrationsManage, h)
}

func registerAuditRoutes(r *common.PermRouter, h *handlers.AuditHandler) {
	r.Get("/audit", auth.PermAuditRead, h.List)
	r.Get("/audit/filter-options", auth.PermAuditRead, h.FilterOptions)
}

// registerLDAPMappingRoutes ограничивает операции с сопоставлениями правом users.manage.
func registerLDAPMappingRoutes(r *common.PermRouter, h *handlers.UsersHandler) {
	r.Get("/ldap-mappings", auth.PermUsersManage, h.ListLDAPMappings)
	r.Post("/ldap-mappings", auth.PermUsersManage, h.CreateLDAPMapping)
	r.Get("/ldap-mappings/{id}", auth.PermUsersManage, h.GetLDAPMapping)
	r.Put("/ldap-mappings/{id}", auth.PermUsersManage, h.UpdateLDAPMapping)
	r.Delete("/ldap-mappings/{id}", auth.PermUsersManage, h.DeleteLDAPMapping)
	r.Post("/ldap-mappings/preview", auth.PermUsersManage, h.PreviewLDAPMapping)
}

func scopedEditorHandler(next http.HandlerFunc) http.HandlerFunc {
	return handlers.ConnectionContext(next).ServeHTTP
}

func registerEditorRoutes(
	r *common.PermRouter, webDeps WebDeps, maxBody int64, log *slog.Logger,
) {
	r.Post(
		"/editor/lua",
		auth.PermEditorContractsRead,
		handlers.AnalyzeLua(maxBody, log),
	)
	r.Post(
		"/editor/lua/trial",
		auth.PermEditorContractsRead,
		handlers.TrialLua(maxBody, log),
	)
	r.Post(
		"/editor/postgres/completions",
		auth.PermEditorContractsRead,
		scopedEditorHandler(webDeps.EditorContracts.CompletePostgres(
			webDeps.Sources,
			maxBody,
			log,
		)),
	)
	r.Get(
		"/schema/report",
		auth.PermEditorContractsRead,
		webDeps.EditorContracts.ReportSchema,
	)
	r.Get(
		"/dictionaries",
		auth.PermEditorContractsRead,
		scopedEditorHandler(webDeps.EditorContracts.Dictionaries),
	)
	r.Get(
		"/components",
		auth.PermEditorContractsRead,
		webDeps.EditorContracts.Components,
	)
}

func registerConnectionRoutes(
	r *common.PermRouter,
	h *handlers.ConnectionsHandler,
) {
	const (
		list   = "/connections"
		detail = list + "/{connection_id}"
	)

	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.ConnectionContext, h.KeepDraft)
		r.Get(list, auth.PermConnectionsRead, h.List)
		r.Get(detail, auth.PermConnectionsRead, h.Get)
		r.Get(detail+"/access", auth.PermConnectionsManage, h.Access)
		r.Put(detail+"/access", auth.PermConnectionsManage, h.Access)
		r.Post(list, auth.PermConnectionsManage, h.Create)
		r.Post(list+"/test", auth.PermConnectionsManage, h.TestUnsaved)
		r.Post(detail+"/test", auth.PermConnectionsManage, h.TestSaved)
		r.Put(detail, auth.PermConnectionsManage, h.Update)
		r.Delete(list+"/draft", auth.PermConnectionsManage, h.DiscardDraft)
		r.Delete(detail, auth.PermConnectionsManage, h.Delete)
	})
}

func registerSecretRoutes(r *common.PermRouter, h *handlers.SecretsHandler) {
	const list, detail = "/secrets", "/secrets/{id}"

	r.Get(list, auth.PermSecretsRead, h.List)
	r.Get(detail, auth.PermSecretsRead, h.Get)
	r.Get(detail+"/access", auth.PermSecretsManage, h.Access)
	r.Put(detail+"/access", auth.PermSecretsManage, h.Access)
	r.Post(list, auth.PermSecretsManage, h.Create)
	r.Put(detail, auth.PermSecretsManage, h.Update)
	r.Delete(detail, auth.PermSecretsManage, h.Delete)
}

func registerDashboardRoutes(
	r *common.PermRouter,
	h *handlers.DashboardsHandler,
	maxBody int64,
	session ...httplib.Middleware,
) {
	const (
		library = "/library-panels"
		panel   = library + "/{id}"
		list    = "/dashboards"
		detail  = list + "/{id}"
		conn    = detail + "/connections/{connection_id}"
		dataset = detail + "/datasets/{dataset_id}"
		draft   = detail + "/draft"
		access  = detail + "/access"
	)

	r.Group("", func(r *common.PermRouter) {
		r.Use(session...)
		r.Get(list, auth.PermReportsRead, h.List)
		r.Get(detail, auth.PermReportsRead, h.Get)
		r.Get(detail+"/sources/check", auth.PermReportsRead, h.CheckSources)
		r.Use(h.AuditDenied)
		r.Get(library, auth.PermReportsWrite, h.LibraryList)
		r.Get(panel, auth.PermReportsWrite, h.LibraryGet)
		r.Get(panel+"/versions", auth.PermReportsWrite, h.LibraryList)
		r.Get(panel+"/access", auth.PermReportsWrite, h.LibraryGet)
		r.Get(draft, auth.PermReportsWrite, h.Get)
		r.Get(access, auth.PermReportsWrite, h.Get)
		r.Get(detail+"/links", auth.PermReportsWrite, h.Links)
		r.Get(detail+"/delivery", auth.PermReportsWrite, h.Delivery)
		r.Get(detail+"/versions", auth.PermReportsWrite, h.History)
		r.Get(detail+"/versions/{version}", auth.PermReportsWrite, h.History)
		r.Get(detail+"/compare", auth.PermReportsWrite, h.History)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeDashboardBody(maxBody))
		r.Use(session...)
		r.Post(detail+"/view", auth.PermReportsRead, h.Execute)
		r.Post(detail+"/export", auth.PermReportsRead, h.Export)
		r.Put(conn, auth.PermConnectionsManage, h.SetSource)
		r.Delete(conn, auth.PermConnectionsManage, h.SetSource)
		r.Put(dataset, auth.PermReportsWrite, h.SetSource)
		r.Delete(dataset, auth.PermReportsWrite, h.SetSource)
		r.Use(h.AuditDenied)
		r.Post(list, auth.PermReportsWrite, h.Create)
		r.Put(draft, auth.PermReportsWrite, h.Update)
		r.Post(detail+"/links", auth.PermReportsWrite, h.Links)
		r.Put(detail+"/delivery", auth.PermReportsWrite, h.Delivery)
		r.Delete(detail+"/delivery", auth.PermReportsWrite, h.Delivery)
		r.Delete(detail+"/links/{link_id}", auth.PermReportsWrite, h.Links)
		r.Post(detail+"/preview", auth.PermReportsWrite, h.Execute)
		r.Post(detail+"/publish", auth.PermReportsWrite, h.Update)
		r.Post(detail+"/duplicate", auth.PermReportsWrite, h.Update)
		r.Post(
			detail+"/versions/{version}/rollback",
			auth.PermReportsWrite,
			h.Update,
		)
		r.Post(detail+"/archive", auth.PermReportsWrite, h.Update)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeDatasetAccess(maxBody))
		r.Use(session...)
		r.Use(h.AuditDenied)
		r.Put(access, auth.PermReportsWrite, h.Update)
		r.Put(panel+"/access", auth.PermReportsWrite, h.LibrarySave)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeLibraryPanel(maxBody))
		r.Use(session...)
		r.Use(h.AuditDenied)
		r.Post(library, auth.PermReportsWrite, h.LibraryCreate)
		r.Put(panel, auth.PermReportsWrite, h.LibrarySave)
	})
}

func registerDatasetRoutes(
	r *common.PermRouter,
	h *handlers.DatasetsHandler,
	maxBody int64,
	session ...httplib.Middleware,
) {
	const (
		list   = "/datasets"
		detail = list + "/{id}"
		source = detail + "/connections/{connection_id}"
	)

	r.Group("", func(r *common.PermRouter) {
		r.Use(session...)
		r.Get(list, auth.PermReportsRead, h.List)
		r.Get(detail, auth.PermReportsRead, h.Get)
		r.Get(detail+"/consumers", auth.PermReportsRead, h.ListConsumers)
		r.Get(detail+"/source", auth.PermReportsRead, h.GetSource)
		r.Get(detail+"/versions", auth.PermReportsRead, h.ListVersions)
		r.Get(detail+"/versions/{version}", auth.PermReportsRead, h.GetVersion)
		r.Put(source, auth.PermConnectionsManage, h.SetConnection)
		r.Delete(source, auth.PermConnectionsManage, h.SetConnection)
		r.Use(h.AuditDenied)
		r.Get(detail+"/draft", auth.PermReportsWrite, h.GetDraft)
		r.Get(detail+"/access", auth.PermReportsWrite, h.GetAccess)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeDatasetBody(maxBody))
		r.Use(session...)
		r.Post(detail+"/query", auth.PermReportsRead, h.Query)
		r.Post(detail+"/results", auth.PermReportsRead, h.ResultHistory)
		r.Use(h.AuditDenied)
		r.Post(list, auth.PermReportsWrite, h.Create)
		r.Post(detail+"/archive", auth.PermReportsWrite, h.Lifecycle)
		r.Delete(detail, auth.PermReportsWrite, h.Lifecycle)
		r.Put(detail+"/draft", auth.PermReportsWrite, h.SaveDraft)
		r.Post(detail+"/publish", auth.PermReportsWrite, h.Publish)
		r.Post(detail+"/refresh", auth.PermReportsWrite, h.Refresh)
		r.Post(
			detail+"/results/{result_id}/restore",
			auth.PermReportsWrite,
			h.RestoreResult,
		)
		r.Post(detail+"/rollback", auth.PermReportsWrite, h.Publish)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeDatasetAccess(maxBody))
		r.Use(session...)
		r.Use(h.AuditDenied)
		r.Put(detail+"/access", auth.PermReportsWrite, h.SetAccess)
	})
}

func registerScriptRoutes(r *common.PermRouter, h *handlers.ScriptsHandler) {
	const list, detail = "/scripts", "/scripts/{id}"

	r.Group("", func(r *common.PermRouter) {
		r.Use(h.AuditDenied)
		r.Get(list, auth.PermScriptsRead, h.List)
		r.Get(detail, auth.PermScriptsRead, h.Get)
		r.Get(detail+"/access", auth.PermScriptsManage, h.GetAccess)
		r.Put(detail+"/access", auth.PermScriptsManage, h.SetAccess)
		r.Get(detail+"/versions", auth.PermScriptsRead, h.ListVersions)
		r.Get(detail+"/versions/{version}", auth.PermScriptsRead, h.GetVersion)
		r.Get(detail+"/diff", auth.PermScriptsRead, h.DiffVersions)
		r.Post(list, auth.PermScriptsManage, h.Create)
		r.Put(detail, auth.PermScriptsManage, h.Update)
		r.Delete(detail, auth.PermScriptsManage, h.Delete)
		r.Post(detail+"/rollback", auth.PermScriptsManage, h.Rollback)
	})
}

func registerSharedEntityRoutes(
	r *common.PermRouter,
	h *handlers.SharedEntitiesHandler,
) {
	const topics = "/chats/{id}/topics"

	r.Get(topics, auth.PermSharedEntitiesRead, h.ListTopics)
	r.Post(topics, auth.PermManageDelivery, h.CreateTopic)
	r.Post("/crons/preview", auth.PermManageDelivery, h.PreviewCron)

	for _, resource := range []struct {
		path string
		kind shareddelivery.Kind
	}{
		{"/recipients", shareddelivery.Recipient},
		{"/chats", shareddelivery.Chat},
		{"/crons", shareddelivery.Cron},
	} {
		detail := resource.path + "/{id}"
		r.Get(resource.path, auth.PermSharedEntitiesRead, h.List(resource.kind))
		r.Get(detail, auth.PermSharedEntitiesRead, h.Get(resource.kind))
		r.Get(
			detail+"/access",
			auth.PermManageDelivery,
			h.Access(resource.kind),
		)
		r.Put(
			detail+"/access",
			auth.PermManageDelivery,
			h.Access(resource.kind),
		)

		if resource.kind != shareddelivery.Chat {
			r.Post(
				resource.path,
				auth.PermManageDelivery,
				h.Create(resource.kind),
			)
		}

		r.Put(detail, auth.PermManageDelivery, h.Update(resource.kind))
		r.Delete(detail, auth.PermManageDelivery, h.Delete(resource.kind))
	}
}

func RegisterAlertRuleRoutes(
	r *common.PermRouter,
	h *handlers.AlertRulesHandler,
) {
	const list, detail = "/alert-rules", "/alert-rules/{id}"

	r.Get(list, auth.PermSharedEntitiesRead, h.List)
	r.Get(detail, auth.PermSharedEntitiesRead, h.Get)
	r.Get(detail+"/access", auth.PermManageDelivery, h.Access)
	r.Put(detail+"/access", auth.PermManageDelivery, h.Access)
	r.Post(list, auth.PermManageDelivery, h.Create)
	r.Put(detail, auth.PermManageDelivery, h.Update)
	r.Delete(detail, auth.PermManageDelivery, h.Delete)
}

// Addr возвращает адрес прослушивания HTTP-сервера.
func (s *Server) Addr() string {
	return s.srv.Addr
}

// Router returns the underlying router so callers can register routes
// after construction, once all handler dependencies are built.
func (s *Server) Router() *httplib.Router {
	return s.router
}

// PermRoutes returns the registry of routes registered with a permission,
// used by the role matrix tests.
func (s *Server) PermRoutes() []common.PermRoute {
	return s.perms.Routes()
}

// Run запускает HTTP-сервер и возвращает ошибку его работы.
func (s *Server) Run() error {
	if err := s.srv.ListenAndServe(); err != nil &&
		!errors.Is(err, http.ErrServerClosed) {
		return err
	}

	return nil
}

// Start запускает HTTP-сервер в отдельной горутине.
func (s *Server) Start() {
	go func() {
		if err := s.Run(); err != nil {
			s.log.Error("http server stopped", slog.Any("error", err))
		}
	}()
}

// Shutdown корректно останавливает HTTP-сервер с заданным контекстом.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.Shutdown(ctx)
}

func registerPublicRoutes(
	router *httplib.Router,
	mw *middlewares.MW,
	webDeps WebDeps,
	reportHandler *handlers.Handler,
	maxBody int64,
) {
	router.Mux().
		HandleFunc("GET /shared/dashboards/{token}", webDeps.Dashboards.SharedPage)
	router.Group("/api/v1/public", func(r *httplib.Router) {
		r.Use(mw.NoStore)
		r.Post(
			"/dashboards/{token}/view",
			webDeps.Dashboards.PublicView(maxBody),
		)
		r.Post(
			"/dashboards/{token}/export",
			webDeps.Dashboards.PublicExport(maxBody),
		)
		r.Get(
			"/report/{token}",
			reportHandler.GetGeneratedReportByToken(webDeps.Trusted),
		)
	})
}
