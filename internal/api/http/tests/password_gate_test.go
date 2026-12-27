package tests

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	http2 "prism/internal/api/http"
	"prism/internal/api/http/dto"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/web"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Значения ниже задают маршруты и учётные данные для проверки обязательной смены пароля.
const (
	// gateTok содержит тестовый токен сессии для проверки смены пароля.
	gateTok = "gate-tok"
)

// lookupGate — сессия админа, созданного при первом запуске: флаг обязательной
// смены пароля включается после сброса и на первом входе.
func lookupGate(p pgxmock.PgxPoolIface, must bool) {
	lookupSessionRole(p, auth.RoleAdmin, must)
}

func lookupSessionRole(p pgxmock.PgxPoolIface, role string, must bool) {
	now := time.Now()

	p.ExpectQuery("from sessions s join accounts a").
		WithArgs(auth.HashToken(gateTok)).
		WillReturnRows(
			pgxmock.NewRows([]string{
				"id", "account_id", "csrf_token", "created_at",
				"last_request_at", "login", "display_name", "email", "source",
				"role", "permissions", "disabled", "must_change_password",
				"ad_denied", "ad_checked_at", "telegram_linked",
			}).AddRow(
				pgtype.UUID{Bytes: uuid.MustParse(
					"00000000-0000-0000-0000-0000000000a1",
				), Valid: true},
				pgtype.UUID{Bytes: uuid.MustParse(
					"00000000-0000-0000-0000-00000000acc1",
				), Valid: true},
				"csrf", now, now, "ivanov", "Ivan", "i@x.io", "local", role,
				[]string{}, false, must, false, pgtype.Timestamptz{}, true,
			),
		)
}

// Первый вход с обязательной сменой пароля (API-LOC-05): маршрут закрыт
// 403 password_change_required, me доступен и сообщает флаг; после смены
// пароля маршрут открывается.
func TestServer_PasswordChangeRequired(t *testing.T) {
	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	log := slog.New(slog.DiscardHandler)
	sessions := auth.NewSessions(pool)
	deps := testWeb(log)

	deps.Sessions = sessions
	deps.Auth = handlers.NewAuthHandler(
		auth.NewLogin(pool),
		sessions,
		nil,
		"",
		"Europe/Moscow",
		true,
		1024,
		log,
	)

	srv := http2.New(
		&http2.Config{MaxBodyBytes: 1024},
		&web.Config{Enabled: true},
		handlers.NewHandler(notFoundProvider{}, log),
		deps,
		log,
	)

	call := func(target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, target, http.NoBody)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: gateTok})

		rec := httptest.NewRecorder()
		srv.Router().Mux().ServeHTTP(rec, req)

		return rec
	}

	lookupGate(pool, true)

	rec := call("/api/v1/auth/sessions")
	validateOpenAPIResponse(t, "GET /api/v1/auth/sessions", rec)

	var blocked struct {
		// Error — сведения об ошибке HTTP-ответа.
		Error string `json:"error"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &blocked); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusForbidden ||
		blocked.Error != "password_change_required" {
		t.Fatalf("before change: %d %s", rec.Code, rec.Body)
	}

	lookupGate(pool, true)
	pool.ExpectQuery("from account_groups").WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "description"}))

	expectNoDelivery(pool)

	rec = call("/api/v1/auth/me")
	validateOpenAPIResponse(t, "GET /api/v1/auth/me", rec)

	var me dto.MeResponse

	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusOK || !me.MustChangePassword ||
		!me.TelegramLinked || me.ReportTimezone != "Europe/Moscow" {
		t.Fatalf("me before change: %d %s", rec.Code, rec.Body)
	}

	// Смена пароля завершена: флаг снят, тот же маршрут отвечает 200.
	lookupGate(pool, false)
	pool.ExpectQuery("from sessions where account_id").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(
			pgxmock.NewRows(
				[]string{
					"id",
					"created_at",
					"last_request_at",
					"ip",
					"user_agent",
				},
			),
		)

	if rec = call("/api/v1/auth/sessions"); rec.Code != http.StatusOK {
		t.Fatalf("after change: %d %s", rec.Code, rec.Body)
	}

	validateOpenAPIResponse(t, "GET /api/v1/auth/sessions", rec)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
