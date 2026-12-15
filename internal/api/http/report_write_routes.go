package http

import (
	"support_bot/internal/api/http/authmw"
	"support_bot/internal/api/http/handlers"
	"support_bot/internal/auth"
)

func registerReportWriteRoutes(
	r *authmw.PermRouter,
	reports *handlers.ReportsHandler,
) {
	r.Use(reports.CheckReportWriteAccess)
	r.Post("/reports", auth.PermReportsWrite, reports.Create)
	r.Put("/reports/{id}", auth.PermReportsWrite, reports.Update)
	r.Post("/reports/validate", auth.PermReportsWrite, reports.Validate)
	r.Post("/reports/{id}/validate", auth.PermReportsWrite, reports.Validate)
}
