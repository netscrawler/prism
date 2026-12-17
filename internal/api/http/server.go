package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"

	openapi "support_bot/docs/lk"
	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/api/http/middlewares"
	"support_bot/internal/auth"
	"support_bot/internal/lk"
	"support_bot/internal/pkg/httplib"
	"support_bot/internal/shareddelivery"
)

// Server объединяет HTTP-сервер, маршруты и конфигурацию.
type Server struct {
	// srv HTTP-сервер, обслуживающий запросы.
	srv *http.Server
	// router маршрутизатор HTTP-запросов.
	router *httplib.Router
	// perms маршрутизатор с проверкой разрешений.
	perms *authmw.PermRouter

	// cfg конфигурация HTTP-сервера.
	cfg *Config
	// log журнал событий обработчика.
	log *slog.Logger
}

// LKDeps — зависимости маршрутов личного кабинета.
type LKDeps struct {
	// Auth обработчик входа и сессионных операций.
	Auth *handlers.AuthHandler
	// Users обработчик управления учётными записями.
	Users *handlers.UsersHandler
	// Audit обработчик чтения журнала аудита.
	Audit *handlers.AuditHandler
	// SystemStatus обработчик системной диагностики.
	SystemStatus http.HandlerFunc
	// Groups группы доступа пользователя.
	Groups *handlers.GroupsHandler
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
	lkCfg *lk.Config,
	reportHandler *handlers.Handler,
	lkDeps LKDeps,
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

	router.Group("/api/v1/public", func(r *httplib.Router) {
		r.Use(mw.NoStore)
		r.Get(
			"/report/{token}",
			reportHandler.GetGeneratedReportByToken(lkDeps.Trusted),
		)
	})

	// Маршруты auth/lk регистрируются здесь только при lk.enabled; catch-all
	// всегда, чтобы 404 прошёл через цепочку группы (JSON, request id, no-store).
	notFound := func(w http.ResponseWriter, r *http.Request) {
		httplib.ErrNotFound.WriteCtx(w, r)
	}

	for _, prefix := range []string{"/api/v1/auth", "/api/v1/lk"} {
		router.Group(prefix, func(r *httplib.Router) {
			r.Use(mw.NoStore)
			r.HandleFunc("", "/", notFound)
		})
	}

	// Все маршруты auth/lk, кроме login/logout, регистрируются только через
	// обёртку: право — обязательный аргумент, реестр — основа тестов матрицы.
	perms := authmw.NewPermRouter(router)

	if lkCfg.Enabled {
		// login и logout — до/вне аутентификации: Principal ещё нет,
		// право им не назначается.
		router.Group("/api/v1/auth", func(r *httplib.Router) {
			r.Use(mw.NoStore)

			r.Group("", func(r *httplib.Router) {
				// Лимитер стоит до разбора тела.
				r.Use(
					authmw.Middleware(lkDeps.Limiter, lkDeps.Trusted),
					authmw.CheckOrigin(lkCfg.PublicOrigin),
				)
				r.Post("/login", lkDeps.Auth.Login)
			})

			// Logout сам разбирает cookie: просроченная сессия не даёт 401.
			r.Post("/logout", lkDeps.Auth.Logout)
		})

		perms.Group("/api/v1/auth", func(r *authmw.PermRouter) {
			r.Use(mw.NoStore)
			r.Use(
				authmw.Authenticate(lkDeps.Sessions, lkDeps.Trusted, log),
				authmw.RequirePasswordChange,
				authmw.RequireSession,
				authmw.CSRF(lkCfg.PublicOrigin),
			)
			r.Get("/me", auth.PermSelfManage, lkDeps.Auth.Me)
			r.Get(
				"/sessions", auth.PermSelfManage, lkDeps.Auth.ListSessions,
			)
			r.Delete(
				"/sessions/{session_id}",
				auth.PermSelfManage,
				lkDeps.Auth.DeleteSession,
			)
			r.Get("/tokens", auth.PermSelfManage, lkDeps.Auth.ListTokens)
			r.Post("/tokens", auth.PermSelfManage, lkDeps.Auth.CreateToken)
			r.Post(
				"/telegram-link",
				auth.PermSelfManage,
				lkDeps.Auth.IssueTelegramLinkCode,
			)
			r.Delete(
				"/telegram-link",
				auth.PermSelfManage,
				lkDeps.Auth.UnlinkTelegram,
			)
			r.Delete(
				"/tokens/{token_id}",
				auth.PermSelfManage,
				lkDeps.Auth.RevokeToken,
			)
			r.Post(
				"/password", auth.PermSelfManage, lkDeps.Auth.ChangePassword,
			)
		})

		// Группа lk: та же цепочка аутентификации, что у auth, каждый
		// маршрут — со своим правом.
		perms.Group("/api/v1/lk", func(r *authmw.PermRouter) {
			r.Use(mw.NoStore)

			session := []httplib.Middleware{
				authmw.Authenticate(lkDeps.Sessions, lkDeps.Trusted, log),
				authmw.RequirePasswordChange,
				authmw.RequireSession,
				authmw.CSRF(lkCfg.PublicOrigin),
			}
			registerReportWriteRoutes(
				r,
				lkDeps.Reports,
				cfg.MaxBodyBytes,
				session...)
			r.Group("", func(r *authmw.PermRouter) {
				r.Use(handlers.DecodeRunInput(cfg.MaxBodyBytes))
				r.Use(session...)
				r.Post(
					"/reports/{id}/runs",
					auth.PermReportsRead,
					lkDeps.Runs.Create,
				)
			})
			r.Use(session...)
			r.Get("/audit", auth.PermAuditRead, lkDeps.Audit.List)
			r.Get(
				"/system/status",
				auth.PermSystemStatusRead,
				lkDeps.SystemStatus,
			)
			r.Post(
				"/runs/preview",
				auth.PermReportsWrite,
				lkDeps.Runs.Preview(cfg.MaxBodyBytes),
			)
			r.Get("/runs", auth.PermReportsRead, lkDeps.Runs.List)
			r.Get("/runs/{id}", auth.PermReportsRead, lkDeps.Runs.Get)
			r.Get(
				"/runs/{id}/artifacts/{artifact_id}",
				auth.PermReportsRead,
				lkDeps.Runs.DownloadArtifact,
			)
			r.Post(
				"/users/{user_id}/reset-password",
				auth.PermUsersManage,
				lkDeps.Auth.ResetPassword,
			)
			r.Delete(
				"/users/{user_id}/telegram-link",
				auth.PermUsersManage,
				lkDeps.Users.UnlinkTelegram,
			)
			r.Get(
				"/ldap-tombstones",
				auth.PermUsersManage,
				lkDeps.Users.ListLDAPTombstones,
			)
			r.Delete(
				"/ldap-tombstones/{id}",
				auth.PermUsersManage,
				lkDeps.Users.DeleteLDAPTombstone,
			)
			registerLDAPMappingRoutes(r, lkDeps.Users)
			r.Get("/users", auth.PermUsersManage, lkDeps.Users.List)
			r.Post("/users", auth.PermUsersManage, lkDeps.Users.Create)
			r.Get(
				"/users/{user_id}",
				auth.PermUsersManage,
				lkDeps.Users.Get,
			)
			r.Put(
				"/users/{user_id}",
				auth.PermUsersManage,
				lkDeps.Users.Update,
			)
			r.Delete(
				"/users/{user_id}",
				auth.PermUsersManage,
				lkDeps.Users.Delete,
			)
			r.Post(
				"/users/{user_id}/unlock",
				auth.PermUsersManage,
				lkDeps.Users.Unlock,
			)
			r.Delete(
				"/users/{user_id}/sessions",
				auth.PermUsersManage,
				lkDeps.Users.EvictSessions,
			)
			r.Get(
				"/users/{user_id}/tokens",
				auth.PermUsersManage,
				lkDeps.Users.ListUserTokens,
			)
			r.Delete(
				"/users/{user_id}/tokens/{token_id}",
				auth.PermUsersManage,
				lkDeps.Users.RevokeUserToken,
			)
			// Список групп доступен и editor'у (только ID и имя,
			// LK-ROLE-05), ведение групп — admin.
			r.Get("/groups", auth.PermGroupsRead, lkDeps.Groups.List)
			r.Post("/groups", auth.PermUsersManage, lkDeps.Groups.Create)
			r.Get(
				"/groups/{group_id}",
				auth.PermUsersManage,
				lkDeps.Groups.Get,
			)
			r.Put(
				"/groups/{group_id}",
				auth.PermUsersManage,
				lkDeps.Groups.Update,
			)
			r.Delete(
				"/groups/{group_id}",
				auth.PermUsersManage,
				lkDeps.Groups.Delete,
			)
			registerLKResourceRoutes(
				r,
				lkDeps,
				cfg.MaxBodyBytes,
				lkCfg.PublicOrigin,
			)
			r.Get(
				"/schema/report",
				auth.PermEditorContractsRead,
				lkDeps.EditorContracts.ReportSchema,
			)
			r.Get(
				"/dictionaries",
				auth.PermEditorContractsRead,
				lkDeps.EditorContracts.Dictionaries,
			)
			r.Get(
				"/components",
				auth.PermEditorContractsRead,
				lkDeps.EditorContracts.Components,
			)
		})
	}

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
		w.Header().Set("Content-Type", "application/yaml")

		if _, err := w.Write(openapi.Spec); err != nil {
			log.Warn("write openapi spec", slog.Any("error", err))
		}
	}
}

// registerLDAPMappingRoutes ограничивает операции с сопоставлениями правом users.manage.
func registerLDAPMappingRoutes(r *authmw.PermRouter, h *handlers.UsersHandler) {
	r.Get("/ldap-mappings", auth.PermUsersManage, h.ListLDAPMappings)
	r.Post("/ldap-mappings", auth.PermUsersManage, h.CreateLDAPMapping)
	r.Get("/ldap-mappings/{id}", auth.PermUsersManage, h.GetLDAPMapping)
	r.Put("/ldap-mappings/{id}", auth.PermUsersManage, h.UpdateLDAPMapping)
	r.Delete("/ldap-mappings/{id}", auth.PermUsersManage, h.DeleteLDAPMapping)
	r.Post("/ldap-mappings/preview", auth.PermUsersManage, h.PreviewLDAPMapping)
}

func registerConnectionRoutes(
	r *authmw.PermRouter,
	h *handlers.ConnectionsHandler,
) {
	const (
		list   = "/connections"
		detail = list + "/{connection_id}"
	)

	r.Get(list, auth.PermConnectionsRead, h.List)
	r.Get(detail, auth.PermConnectionsRead, h.Get)
	r.Post(list, auth.PermConnectionsManage, h.Create)
	r.Post(list+"/test", auth.PermConnectionsManage, h.TestUnsaved)
	r.Post(detail+"/test", auth.PermConnectionsManage, h.TestSaved)
	r.Put(detail, auth.PermConnectionsManage, h.Update)
	r.Delete(detail, auth.PermConnectionsManage, h.Delete)
}

func registerSecretRoutes(r *authmw.PermRouter, h *handlers.SecretsHandler) {
	const list, detail = "/secrets", "/secrets/{id}"

	r.Get(list, auth.PermSecretsRead, h.List)
	r.Get(detail, auth.PermSecretsRead, h.Get)
	r.Post(list, auth.PermSecretsManage, h.Create)
	r.Put(detail, auth.PermSecretsManage, h.Update)
	r.Delete(detail, auth.PermSecretsManage, h.Delete)
}

func registerScriptRoutes(r *authmw.PermRouter, h *handlers.ScriptsHandler) {
	const list, detail = "/scripts", "/scripts/{id}"

	r.Group("", func(r *authmw.PermRouter) {
		r.Use(h.AuditDenied)
		r.Get(list, auth.PermScriptsRead, h.List)
		r.Get(detail, auth.PermScriptsRead, h.Get)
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
	r *authmw.PermRouter,
	h *handlers.SharedEntitiesHandler,
) {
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
		r.Post(resource.path, auth.PermManageDelivery, h.Create(resource.kind))
		r.Put(detail, auth.PermManageDelivery, h.Update(resource.kind))
		r.Delete(detail, auth.PermManageDelivery, h.Delete(resource.kind))
	}
}

func registerAlertRuleRoutes(
	r *authmw.PermRouter,
	h *handlers.AlertRulesHandler,
) {
	const list, detail = "/alert-rules", "/alert-rules/{id}"

	r.Get(list, auth.PermSharedEntitiesRead, h.List)
	r.Get(detail, auth.PermSharedEntitiesRead, h.Get)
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
func (s *Server) PermRoutes() []authmw.PermRoute {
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
