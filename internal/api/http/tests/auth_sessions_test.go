package tests

import (
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/api/http/dto"
	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Значения ниже задают SQL-запросы и токены для проверки сессий.
const (
	// accountGroupsQ содержит SQL-шаблон чтения групп учётки.
	accountGroupsQ = "from account_groups"
	// getSessQ содержит SQL-шаблон чтения сессии по идентификатору.
	getSessQ = "from sessions s join accounts a"
	// delSessQ содержит SQL-шаблон удаления сессии.
	delSessQ = "delete from sessions where id"
	// listQ содержит SQL-шаблон чтения списка сессий.
	listQ = "from sessions where account_id"
	// sessTok содержит тестовый токен сессии.
	sessTok = "tok"
	// sessCSRF содержит CSRF-токен тестовой сессии.
	sessCSRF = "csrf-1"
)

var (
	// curID — идентификатор текущей тестовой сессии.
	curID = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	// otherID — идентификатор другой тестовой сессии.
	otherID = uuid.MustParse("00000000-0000-0000-0000-0000000000b2")
)

// pg преобразует UUID в валидное значение PostgreSQL для теста.
func pg(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

// expectNoAccountGroups настраивает чтение учётки без назначенных групп.
func expectNoAccountGroups(pool pgxmock.PgxPoolIface, id uuid.UUID) {
	pool.ExpectQuery(accountGroupsQ).WithArgs(pg(id)).
		WillReturnRows(pgxmock.NewRows([]string{"id", "name", "description"}))
	expectNoDelivery(pool)
}

func expectNoDelivery(pool pgxmock.PgxPoolIface) {
	pool.ExpectQuery("PersonalRecipient").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"email", "telegram_id"}).AddRow("", nil))
	pool.ExpectQuery("ActiveDeliveryBots").
		WillReturnRows(pgxmock.NewRows([]string{"telegram", "max_id", "smtp", "smb"}).AddRow("", "", false, false))
}

// expectLookup настраивает ожидания SQL-запроса для lookup.
func expectLookup(p pgxmock.PgxPoolIface) {
	now := time.Now()
	p.ExpectQuery(getSessQ).WithArgs(auth.HashToken(sessTok)).WillReturnRows(
		pgxmock.NewRows([]string{
			"id",
			"account_id",
			"csrf_token",
			"created_at",
			"last_request_at",
			"login",
			"display_name",
			"email",
			"source",
			"role",
			"permissions",
			"disabled",
			"must_change_password",
			"ad_denied",
			"ad_checked_at",
			"telegram_linked",
		}).AddRow(
			pg(
				curID,
			), pg(uuid.MustParse("00000000-0000-0000-0000-00000000acc1")),
			sessCSRF, now, now, "ivanov", "Ivan", "i@x.io", "local", "admin",
			[]string{}, false, false, false, pgtype.Timestamptz{}, false,
		),
	)
}

// callSess вызывает хендлер под ручной подстановкой сессии (как Authenticate+CSRF в сервере).
func callSess(
	t *testing.T,
	setup func(pgxmock.PgxPoolIface),
	method, target string,
	csrf bool,
	cookie bool,
) *httptest.ResponseRecorder {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	setup(pool)

	s := auth.NewSessions(pool)
	h := handlers.NewAuthHandler(
		auth.NewLogin(
			pool,
		),
		s,
		nil,
		"",
		testReportTimezone,
		true,
		1024,
		slog.New(slog.DiscardHandler),
	)
	req := httptest.NewRequest(method, target, http.NoBody)

	if cookie {
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sessTok})
	}

	if csrf {
		req.Header.Set(httplib.XCSRFToken, sessCSRF)
	}

	rec := httptest.NewRecorder()

	// Маршрутизация и Authenticate — как в сервере.
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/auth/logout", h.Logout)
	mux.Handle(
		"GET /api/v1/auth/me",
		middlewares.Authenticate(s,
			nil,
			slog.New(slog.DiscardHandler),
		)(
			http.HandlerFunc(h.Me),
		),
	)
	mux.Handle(
		"GET /api/v1/auth/sessions",
		middlewares.Authenticate(s,
			nil,
			slog.New(slog.DiscardHandler),
		)(
			http.HandlerFunc(h.ListSessions),
		),
	)
	mux.Handle(
		"DELETE /api/v1/auth/sessions/{session_id}",
		middlewares.Authenticate(s,
			nil,
			slog.New(slog.DiscardHandler),
		)(
			middlewares.CSRF("")(http.HandlerFunc(h.DeleteSession)),
		),
	)
	mux.ServeHTTP(rec, req)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	return rec
}

// cleared проверяет, что сессионная cookie очищена в HTTP-ответе.
func cleared(rec *httptest.ResponseRecorder) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName && c.MaxAge < 0 {
			return true
		}
	}

	return false
}

// TestLogout проверяет удаление сессии и cookie при выходе.
func TestLogout(t *testing.T) {
	url := "/api/v1/auth/logout"

	rec := callSess(t, func(p pgxmock.PgxPoolIface) {
		expectLookup(p)
		p.ExpectBegin()
		p.ExpectExec(delSessQ).WithArgs(pg(curID), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPost, url, true, true)
	if rec.Code != http.StatusNoContent || !cleared(rec) {
		t.Fatalf("status = %d cleared = %v", rec.Code, cleared(rec))
	}

	rec = callSess(t, expectLookup, http.MethodPost, url, false, true)
	if rec.Code != http.StatusForbidden || cleared(rec) {
		t.Fatalf("no csrf: status = %d", rec.Code)
	}

	rec = callSess(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(getSessQ).WithArgs(auth.HashToken(sessTok)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
	}, http.MethodPost, url, false, true)
	if rec.Code != http.StatusNoContent || !cleared(rec) {
		t.Fatalf("unknown cookie: status = %d", rec.Code)
	}

	rec = callSess(
		t,
		func(pgxmock.PgxPoolIface) {},
		http.MethodPost,
		url,
		false,
		false,
	)
	if rec.Code != http.StatusNoContent || !cleared(rec) {
		t.Fatalf("no cookie: status = %d", rec.Code)
	}
}

// TestMe проверяет ответ с данными текущего пользователя.
func TestMe(t *testing.T) {
	rec := callSess(
		t,
		func(pool pgxmock.PgxPoolIface) {
			expectLookup(pool)
			expectNoAccountGroups(pool, accID)
		},
		http.MethodGet,
		"/api/v1/auth/me",
		false,
		true,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	var got dto.MeResponse

	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if got.Role != "admin" || got.CSRFToken == nil ||
		*got.CSRFToken != sessCSRF || got.ReportTimezone != testReportTimezone {
		t.Fatalf("body = %s", rec.Body)
	}
}

// TestListSessions проверяет список сессий пользователя.
func TestListSessions(t *testing.T) {
	rec := callSess(t, func(p pgxmock.PgxPoolIface) {
		expectLookup(p)

		now := time.Now()
		p.ExpectQuery(listQ).WithArgs(pgxmock.AnyArg()).WillReturnRows(
			pgxmock.NewRows([]string{"id", "created_at", "last_request_at", "ip", "user_agent"}).
				AddRow(pg(curID), pgtype.Timestamptz{Time: now, Valid: true}, pgtype.Timestamptz{Time: now, Valid: true}, nil, "ua").
				AddRow(pg(otherID), pgtype.Timestamptz{Time: now, Valid: true}, pgtype.Timestamptz{Time: now, Valid: true}, nil, "ua2"),
		)
	}, http.MethodGet, "/api/v1/auth/sessions", false, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	var got struct {
		// Items — элементы страницы ответа.
		Items []dto.Session `json:"items"`
		// Total — общее число элементов списка.
		Total int `json:"total"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if got.Total != 2 || !got.Items[0].Current || got.Items[1].Current ||
		got.Items[0].IP != nil {
		t.Fatalf("body = %s", rec.Body)
	}
}

// TestDeleteSession проверяет удаление выбранной сессии.
func TestDeleteSession(t *testing.T) {
	url := "/api/v1/auth/sessions/" + otherID.String()

	rec := callSess(t, func(p pgxmock.PgxPoolIface) {
		expectLookup(p)
		p.ExpectBegin()
		p.ExpectExec(delSessQ).WithArgs(pg(otherID), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodDelete, url, true, true)
	if rec.Code != http.StatusNoContent || cleared(rec) {
		t.Fatalf("own: status = %d", rec.Code)
	}

	rec = callSess(t, func(p pgxmock.PgxPoolIface) {
		expectLookup(p)
		p.ExpectBegin()
		p.ExpectExec(delSessQ).WithArgs(pg(otherID), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		p.ExpectCommit()
	}, http.MethodDelete, url, true, true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign: status = %d", rec.Code)
	}

	rec = callSess(t, expectLookup, http.MethodDelete, url, false, true)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no csrf: status = %d", rec.Code)
	}

	rec = callSess(t, expectLookup, http.MethodDelete,
		"/api/v1/auth/sessions/"+strings.Repeat("x", 3), true, true)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("bad uuid: status = %d", rec.Code)
	}
}

// TestMe_Token проверяет ответ текущего пользователя при входе по токену.
func TestMe_Token(t *testing.T) {
	// Тестовые константы ниже задают стабильные входные данные сценария.
	// tok задаёт тестовый токен доступа.
	const tok = "api_secret"

	p, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(p.Close)

	id := pg(curID)
	p.ExpectQuery("from api_tokens t join accounts a").
		WithArgs(auth.HashToken(tok)).
		WillReturnRows(pgxmock.NewRows([]string{
			"id",
			"account_id",
			"expires_at",
			"last_used_at",
			"revoked_at",
			"login",
			"display_name",
			"email",
			"source",
			"role",
			"permissions",
			"disabled",
			"must_change_password",
			"ad_denied",
			"ad_checked_at",
			"telegram_linked",
		}).AddRow(
			id, id, time.Now().Add(time.Hour), time.Now(), pgtype.Timestamptz{},
			"ivanov", "Ivan", "i@x.io", "local", "admin", []string{}, false, false, false, pgtype.Timestamptz{}, true,
		),
		)
	expectNoAccountGroups(p, curID)

	s := auth.NewSessions(p)
	h := handlers.NewAuthHandler(
		auth.NewLogin(p),
		s,
		nil,
		"",
		testReportTimezone,
		true,
		1024,
		slog.New(slog.DiscardHandler),
	)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", http.NoBody)
	req.Header.Set(httplib.Authorization, "Bearer "+tok)

	rec := httptest.NewRecorder()
	middlewares.Authenticate(s, nil, slog.New(slog.DiscardHandler))(
		http.HandlerFunc(h.Me),
	).
		ServeHTTP(rec, req)

	body := rec.Body.String()
	if rec.Code != http.StatusOK ||
		!strings.Contains(body, `"csrf_token":null`) ||
		!strings.Contains(body, `"report_timezone":"`+testReportTimezone+`"`) ||
		!strings.Contains(body, `"telegram_linked":true`) {
		t.Fatalf("status = %d body = %s", rec.Code, body)
	}
}
