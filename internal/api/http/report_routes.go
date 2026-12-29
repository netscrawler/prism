package http

import (
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"
)

func registerReportWriteRoutes(
	r *common.PermRouter,
	reports *handlers.ReportsHandler,
	maxBodyBytes int64,
	session ...httplib.Middleware,
) {
	r.Group("/home", func(r *common.PermRouter) {
		r.Use(handlers.DecodeHomeInput(maxBodyBytes))
		r.Use(session...)
		r.Post("/visits", auth.PermReportsRead, reports.UpdateHome)
		r.Put("/pin", auth.PermReportsRead, reports.UpdateHome)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeReportWrite(maxBodyBytes))
		r.Use(session...)
		r.Use(reports.CheckReportWriteAccess, handlers.ConnectionContext)
		r.Post("/reports", auth.PermReportsWrite, reports.Create)
		r.Put("/reports/{id}", auth.PermReportsWrite, reports.Update)
		r.Post("/reports/validate", auth.PermReportsWrite, reports.Validate)
		r.Post(
			"/reports/{id}/validate",
			auth.PermReportsWrite,
			reports.Validate,
		)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeReportRollback(maxBodyBytes))
		r.Use(session...)
		r.Use(reports.CheckReportWriteAccess)
		r.Post(
			"/reports/{id}/rollback",
			auth.PermReportsWrite,
			reports.Rollback,
		)
	})
	r.Group("/reports/{id}", func(r *common.PermRouter) {
		r.Use(handlers.DecodeReportLifecycle(maxBodyBytes))
		r.Use(session...)
		r.Use(reports.CheckReportWriteAccess)
		r.Post("/archive", auth.PermReportsWrite, reports.Archive)
		r.Post("/restore", auth.PermReportsManage, reports.Restore)
		r.Delete("", auth.PermReportsManage, reports.Delete)
		r.Post("/copy", auth.PermReportsWrite, reports.Copy)
		r.Post("/datasets", auth.PermReportsWrite, reports.CopyDataset)
		r.Post(
			"/extract-dataset",
			auth.PermReportsWrite,
			reports.ExtractDataset,
		)
		r.Put("/access", auth.PermReportsWrite, reports.SetAccess)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodePublicLinkInput(maxBodyBytes))
		r.Use(session...)
		r.Use(reports.CheckReportVisibility(auth.PermPublishReports))
		r.Post(
			"/reports/{id}/links",
			auth.PermPublishReports,
			reports.CreatePublicLink,
		)
	})
}

func registerPublicLinkManagementRoutes(
	r *common.PermRouter,
	reports *handlers.ReportsHandler,
) {
	r.Delete("/links/{id}", auth.PermReportsWrite, reports.RevokePublicLink)
}

func registerReportDetailRoutes(
	r *common.PermRouter,
	reports *handlers.ReportsHandler,
) {
	r.Group("/reports/{id}", func(r *common.PermRouter) {
		r.Use(reports.CheckReportVisibility(auth.PermReportsWrite))
		r.Get("/access", auth.PermReportsWrite, reports.GetAccess)
		r.Get("/links", auth.PermReportsWrite, reports.ListPublicLinks)
		r.Get("/versions", auth.PermReportsWrite, reports.ListVersions)
		r.Get("/versions/{version}", auth.PermReportsWrite, reports.GetVersion)
		r.Get("/diff", auth.PermReportsWrite, reports.DiffVersions)
	})
}

func registerExplorationRoutes(
	r *common.PermRouter,
	deps WebDeps,
	maxBody int64,
	session ...httplib.Middleware,
) {
	h := deps.Explorations

	const (
		draft    = "/exploration-draft"
		item     = "/explorations/{exploration_id}"
		comments = item + "/versions/{version}/comments"
	)

	r.Group("", func(r *common.PermRouter) {
		r.Use(session...)
		r.Get(draft, auth.PermReportsRead, h.Draft)
		r.Get("/explorations", auth.PermReportsRead, h.List)
		r.Get(item, auth.PermReportsRead, h.Read)
		r.Get(item+"/versions", auth.PermReportsRead, h.Versions)
		r.Get(item+"/versions/{version}", auth.PermReportsRead, h.Read)
		r.Get(item+"/access", auth.PermReportsRead, h.Access)
		r.Get(comments, auth.PermReportsRead, h.Comments)
	})
	r.Group("", func(r *common.PermRouter) {
		r.Use(handlers.DecodeExplorationBody(maxBody))
		r.Use(session...)
		r.Put(draft, auth.PermReportsRead, h.Draft)
		r.Post("/explorations", auth.PermReportsRead, h.Save)
		r.Put(item, auth.PermReportsRead, h.Save)
		r.Post(item+"/copy", auth.PermReportsRead, h.Copy)
		r.Post(comments, auth.PermReportsRead, h.Comments)
		r.Put(item+"/access", auth.PermReportsRead, h.Access)
	})
}

func registerResourceRoutes(
	r *common.PermRouter, deps WebDeps, maxBodyBytes int64, publicOrigin string,
) {
	const sessions = "/exploration-sessions"

	r.Post(sessions, auth.PermReportsRead, deps.ExplorationSessions)
	r.Post(
		sessions+"/{session_id}/sql",
		auth.PermReportsRead,
		deps.ExecuteExploration,
	)
	r.Post(
		sessions+"/{session_id}/resume",
		auth.PermReportsRead,
		deps.ExplorationSessions,
	)
	r.Post(
		sessions+"/{session_id}/execute",
		auth.PermReportsRead,
		deps.ExecuteExploration,
	)
	r.Post(
		sessions+"/{session_id}/files",
		auth.PermReportsRead,
		deps.ExecuteExploration,
	)
	r.Delete(
		sessions+"/{session_id}",
		auth.PermReportsRead,
		deps.ExplorationSessions,
	)

	const library = "/exploration-sql-library"

	r.Get(library, auth.PermReportsRead, deps.Explorations.SQLLibrary)
	r.Post(
		library,
		auth.PermReportsRead,
		deps.Explorations.SaveSQL(maxBodyBytes),
	)

	const history = "/exploration-history"

	r.Get(history, auth.PermReportsRead, deps.ExplorationHistory)
	r.Get("/exploration-catalog", auth.PermReportsRead, deps.ExplorationCatalog)
	r.Get(
		history+"/{execution_id}/result",
		auth.PermReportsRead,
		deps.ExplorationHistory,
	)

	const limits = "/exploration-limits"

	r.Get(limits, auth.PermUsersManage, deps.ExplorationLimits)
	r.Put(limits, auth.PermUsersManage, deps.ExplorationLimits)
	registerConnectionRoutes(r, deps.Connections)
	registerSecretRoutes(r, deps.Secrets)
	registerScriptRoutes(r, deps.Scripts)
	registerSharedEntityRoutes(r, deps.SharedEntities)
	RegisterAlertRuleRoutes(r, deps.AlertRules)
	registerReportReadRoutes(r, deps, maxBodyBytes, publicOrigin)
}

func registerReportReadRoutes(
	r *common.PermRouter, deps WebDeps, maxBodyBytes int64, publicOrigin string,
) {
	reports := deps.Reports
	registerPublicLinkManagementRoutes(r, reports)

	r.Get("/home", auth.PermReportsRead, reports.Home)
	r.Get("/reports", auth.PermReportsRead, reports.List)
	r.Get("/reports/{id}", auth.PermReportsRead, reports.Get)
	r.Get(
		"/reports/{id}/view-status",
		auth.PermReportsRead,
		deps.Runs.ViewStatus,
	)
	r.Get(
		"/reports/{id}/params/{name}/options",
		auth.PermReportsRead,
		deps.Runs.ParameterOptions(publicOrigin),
	)
	r.Post(
		"/reports/{id}/outputs/{node_id}/view",
		auth.PermReportsRead,
		deps.Runs.OpenOutput(maxBodyBytes),
	)
	r.Get(
		"/reports/{id}/outputs/{node_id}/view/{result_id}",
		auth.PermReportsRead,
		reports.GetOutputView,
	)
	r.Post(
		"/reports/{id}/dashboards/{node_id}/live",
		auth.PermReportsRead,
		deps.Runs.RefreshDashboard(maxBodyBytes),
	)
	r.Get(
		"/reports/{id}/dashboards/{node_id}/live/{result_id}",
		auth.PermReportsRead,
		reports.GetLiveDashboard,
	)
	r.Post(
		"/reports/{id}/dashboards/{node_id}/click",
		auth.PermReportsRead,
		reports.DashboardClick(maxBodyBytes),
	)
	registerReportDetailRoutes(r, reports)

	r.Group(
		"/reports/{id}/dashboards/{node_id}/versions",
		func(r *common.PermRouter) {
			r.Get("", auth.PermReportsRead, reports.ListDashboardVersions)
			r.Get(
				"/{run_id}",
				auth.PermReportsRead,
				reports.GetDashboardVersion,
			)
		},
	)
}
