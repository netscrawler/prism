package authmw

import (
	"log/slog"
	"net/http"

	"support_bot/internal/audit"
	"support_bot/internal/auth"
)

type telegramLinkResponse struct {
	http.ResponseWriter

	denied bool
}

func (w *telegramLinkResponse) WriteHeader(status int) {
	w.denied = status == http.StatusUnauthorized ||
		status == http.StatusForbidden
	w.ResponseWriter.WriteHeader(status)
}

// auditTelegramLinkDenials records access denials after the actor is authenticated.
func auditTelegramLinkDenials(
	next http.Handler,
	sessions *auth.Sessions,
	log *slog.Logger,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var action string

		switch r.Pattern {
		case "POST /api/v1/auth/telegram-link":
			action = auth.AuditTelegramLinkIssue
		case "DELETE /api/v1/auth/telegram-link",
			"DELETE /api/v1/lk/users/{user_id}/telegram-link":
			action = auth.AuditTelegramLinkUnlink
		default:
			next.ServeHTTP(w, r)

			return
		}

		response := &telegramLinkResponse{ResponseWriter: w}
		next.ServeHTTP(response, r)

		if !response.denied {
			return
		}

		ctx := r.Context()
		if err := sessions.AuditTelegramLinkRejection(
			ctx,
			action,
			audit.ResultDenied,
		); err != nil {
			log.ErrorContext(
				ctx,
				"audit telegram link denial",
				slog.Any("error", err),
			)
		}
	})
}
