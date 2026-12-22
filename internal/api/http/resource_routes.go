package http

import (
	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/pkg/httplib"
)

// RegisterConnectionRoutes регистрирует маршруты подключений.
func RegisterConnectionRoutes(
	r *common.PermRouter,
	h *handlers.ConnectionsHandler,
) {
	registerConnectionRoutes(r, h)
}

// RegisterSecretRoutes регистрирует маршруты секретов.
func RegisterSecretRoutes(r *common.PermRouter, h *handlers.SecretsHandler) {
	registerSecretRoutes(r, h)
}

// RegisterSharedEntityRoutes регистрирует маршруты справочников доставки.
func RegisterSharedEntityRoutes(
	r *common.PermRouter,
	h *handlers.SharedEntitiesHandler,
) {
	registerSharedEntityRoutes(r, h)
}

// RegisterReportEditingRoutes регистрирует запись отчётов, чтение версий и управление ссылками.
func RegisterReportEditingRoutes(
	r *common.PermRouter,
	h *handlers.ReportsHandler,
	maxBodyBytes int64,
	session ...httplib.Middleware,
) {
	registerReportWriteRoutes(r, h, maxBodyBytes, session...)
	r.Group("", func(r *common.PermRouter) {
		r.Use(session...)
		registerReportVersionReadRoutes(r, h)
		registerPublicLinkManagementRoutes(r, h)
	})
}
