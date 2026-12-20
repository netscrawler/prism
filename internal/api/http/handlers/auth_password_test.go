package handlers

import (
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"prism/internal/api/http/authmw"
	"prism/internal/api/http/dto"
	"prism/internal/auth"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Значения ниже задают SQL-запросы и пароль для проверки смены пароля.
const (
	// newPW содержит новый пароль для HTTP-тестов.
	newPW = "BrandNewPassword-1!"
	// byIDQ содержит SQL-шаблон чтения учётной записи по идентификатору.
	byIDQ = "select id, login"
	// chgQ содержит SQL-шаблон изменения локального пароля.
	chgQ = "must_change_password = false"
	// resetQ содержит SQL-шаблон сброса локального пароля.
	resetQ = "must_change_password = true, failed_logins = 0"
	// delAccSessQ содержит SQL-шаблон удаления сессий учётной записи.
	delAccSessQ = "delete from sessions where account_id"
	// revokeAllQ содержит SQL-шаблон отзыва API-токенов учётной записи.
	revokeAllQ = "update api_tokens set revoked_at"
	// changeURL содержит путь HTTP-запроса смены пароля.
	changeURL = "/api/v1/auth/password"
)

// resetURL задаёт путь административного сброса пароля в тестах.
var resetURL = "/api/v1/users/" + otherID.String() + "/reset-password"

// pwCap запоминает аргументы запроса смены/сброса пароля.
type pwCap struct {
	// args аргументы вызова SQL, сохранённые для проверки.
	args []any
}

// Match проверяет аргумент SQL-вызова в тесте.
func (c *pwCap) Match(v any) bool {
	c.args = append(c.args, v)

	return true
}

// callPw вызывает обработчики пароля под цепочкой сервера
// (Authenticate → RequireSession → CSRF, у сброса ещё и право).
func callPw(
	t *testing.T,
	setup func(pgxmock.PgxPoolIface),
	target, body string,
) *httptest.ResponseRecorder {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	expectLookup(pool)
	setup(pool)

	s := auth.NewSessions(pool)
	h := NewAuthHandler(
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
	mux := http.NewServeMux()
	mux.Handle(
		"POST "+changeURL,
		authmw.Authenticate(s,
			nil,
			slog.New(slog.DiscardHandler),
		)(
			authmw.RequireSession(
				authmw.CSRF("")(http.HandlerFunc(h.ChangePassword)),
			),
		),
	)
	mux.Handle(
		"POST /api/v1/users/{user_id}/reset-password",
		authmw.Authenticate(s,
			nil,
			slog.New(slog.DiscardHandler),
		)(
			authmw.RequireSession(
				authmw.CSRF("")(
					authmw.RequirePerm(
						auth.PermUsersManage,
					)(http.HandlerFunc(h.ResetPassword)),
				),
			),
		),
	)

	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: sessTok})
	req.Header.Set("X-Csrf-Token", sessCSRF)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	return rec
}

// accountByID ожидает чтение учётки по id: порядок колонок — как в Scan.
func accountByID(
	p pgxmock.PgxPoolIface,
	id uuid.UUID,
	login, source string,
	failed int32,
	locked pgtype.Timestamptz,
) {
	hash := testHash
	p.ExpectQuery(byIDQ).WithArgs(pg(id)).WillReturnRows(
		pgxmock.NewRows([]string{
			"id", "login", "display_name", "email", "role", "source",
			"permissions", "password_hash", "must_change_password",
			"failed_logins", "locked_until", "disabled", "telegram_linked",
		}).AddRow(
			pg(id), login, "Ivan", "i@x.io", "admin", source,
			[]string{}, &hash, false, failed, locked, false, true,
		),
	)
}

// TestChangePassword_Success проверяет успешную смену пароля через HTTP.
func TestChangePassword_Success(t *testing.T) {
	var newHash pwCap

	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		expectNoAccountGroups(p, accID)
		p.ExpectBegin()
		p.ExpectQuery("from accounts where id").WithArgs(pg(accID)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(accID)))
		accountByID(p, accID, "ivanov", "local", 0, pgtype.Timestamptz{})
		p.ExpectExec(chgQ).WithArgs(pg(accID), &newHash).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec(delAccSessQ).WithArgs(pg(accID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 2))
		p.ExpectExec(revokeAllQ).WithArgs(pg(accID), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec("delete from telegram_link_codes").WithArgs(pg(accID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectExec("insert into sessions").WithArgs(anyArgs(8)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, changeURL,
		`{"current_password":"`+testPW+`","new_password":"`+newPW+`"}`)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}

	c := sessionCookie(t, rec)
	if c.Value == sessTok {
		t.Fatal("cookie not rotated")
	}

	var me dto.MeResponse

	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}

	if me.Login != "ivanov" || me.MustChangePassword || !me.TelegramLinked ||
		me.CSRFToken == nil || *me.CSRFToken == sessCSRF || me.ReportTimezone != testReportTimezone {
		t.Fatalf("me = %+v", me)
	}

	got := *newHash.args[0].(*string)
	if got == testHash || !auth.CheckPassword(got, newPW) {
		t.Fatal("password_hash is not argon2id(new password)")
	}
}

// TestChangePassword_WrongCurrent проверяет отказ при неверном текущем пароле.
func TestChangePassword_WrongCurrent(t *testing.T) {
	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		expectNoAccountGroups(p, accID)
		p.ExpectBegin()
		p.ExpectQuery("from accounts where id").WithArgs(pg(accID)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(accID)))
		accountByID(p, accID, "ivanov", "local", 0, pgtype.Timestamptz{})
		p.ExpectRollback()
	}, changeURL,
		`{"current_password":"S3cretWr0ngPass!","new_password":"`+newPW+`"}`)

	var b errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusUnauthorized || b.Error != "invalid_credentials" {
		t.Fatalf("status = %d body = %+v", rec.Code, b)
	}
}

// TestChangePassword_ShortNew проверяет отказ при коротком новом пароле.
func TestChangePassword_ShortNew(t *testing.T) {
	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		expectNoAccountGroups(p, accID)
	}, changeURL,
		`{"current_password":"`+testPW+`","new_password":"short-pass"}`)

	var b struct {
		// Error — сведения об ошибке HTTP-ответа.
		Error string `json:"error"`
		// Fields — ошибки полей запроса.
		Fields []struct {
			// Field — ошибка одного поля запроса.
			Field string `json:"field"`
		} `json:"fields"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusUnprocessableEntity ||
		b.Error != "validation_failed" ||
		len(b.Fields) != 1 ||
		b.Fields[0].Field != "new_password" {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}

// TestChangePassword_GroupsUnavailable проверяет ответ до начала записи и выпуска cookie.
func TestChangePassword_GroupsUnavailable(t *testing.T) {
	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(accountGroupsQ).
			WithArgs(pg(accID)).
			WillReturnError(pgx.ErrTxClosed)
	}, changeURL,
		`{"current_password":"`+testPW+`","new_password":"`+newPW+`"}`)

	if rec.Code != http.StatusInternalServerError ||
		len(rec.Result().Cookies()) != 0 {
		t.Fatalf("status = %d, want 500 without a session cookie", rec.Code)
	}
}

// Bearer-токену смена пароля запрещена (API-AUTH-05): 403 session_required.
func TestChangePassword_BearerForbidden(t *testing.T) {
	// Тестовые константы ниже задают стабильные входные данные сценария.
	// tok задаёт тестовый токен доступа.
	const tok = "api_secret"

	p, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(p.Close)

	id := pg(accID)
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
			"ivanov", "Ivan", "i@x.io", "local", "admin", []string{}, false, false, false, pgtype.Timestamptz{}, false,
		),
		)

	s := auth.NewSessions(p)
	h := NewAuthHandler(
		auth.NewLogin(p),
		s,
		nil,
		"",
		testReportTimezone,
		true,
		1024,
		slog.New(slog.DiscardHandler),
	)

	req := httptest.NewRequest(http.MethodPost, changeURL,
		strings.NewReader(`{"current_password":"x","new_password":"y"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	authmw.Authenticate(s,
		nil,
		slog.New(slog.DiscardHandler),
	)(
		authmw.RequireSession(
			authmw.CSRF("")(http.HandlerFunc(h.ChangePassword)),
		),
	).ServeHTTP(rec, req)

	if err := p.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	var b errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusForbidden || b.Error != "session_required" {
		t.Fatalf("status = %d body = %+v", rec.Code, b)
	}
}

// TestResetPassword_Self проверяет запрет сброса собственного пароля администратором.
func TestResetPassword_Self(t *testing.T) {
	rec := callPw(
		t,
		func(pgxmock.PgxPoolIface) {},
		"/api/v1/users/"+accID.String()+"/reset-password",
		`{"new_password":"`+newPW+`"}`,
	)

	var b errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusConflict ||
		b.Error != "self_modification_forbidden" {
		t.Fatalf("status = %d body = %+v", rec.Code, b)
	}
}

// Сброс заблокированной учётке: 204, блокировка снята (параметры запроса).
func TestResetPassword_Locked(t *testing.T) {
	var newHash pwCap

	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery("from accounts where id").WithArgs(pg(otherID)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(otherID)))
		accountByID(
			p, otherID, "petrov", "local", 5, pgtype.Timestamptz{
				Time: time.Now().Add(time.Hour), Valid: true,
			},
		)
		p.ExpectExec(resetQ).WithArgs(pg(otherID), &newHash).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec(delAccSessQ).WithArgs(pg(otherID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec(revokeAllQ).WithArgs(pg(otherID), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		p.ExpectExec("delete from telegram_link_codes").WithArgs(pg(otherID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec("update public_links set revoked_at").
			WithArgs(pg(otherID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, resetURL, `{"new_password":"`+newPW+`"}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}

	if cleared(rec) {
		t.Fatal("caller cookie must stay valid")
	}

	got := *newHash.args[0].(*string)
	if got == testHash || !auth.CheckPassword(got, newPW) {
		t.Fatal("password_hash is not argon2id(new password)")
	}
}

// TestResetPassword_NotFound проверяет ответ при сбросе пароля отсутствующей учётной записи.
func TestResetPassword_NotFound(t *testing.T) {
	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery("from accounts where id").WithArgs(pg(otherID)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(otherID)))
		p.ExpectQuery(byIDQ).
			WithArgs(pg(otherID)).
			WillReturnError(pgx.ErrNoRows)
		p.ExpectRollback()
	}, resetURL, `{"new_password":"`+newPW+`"}`)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}

// TestResetPassword_NonLocal проверяет запрет сброса пароля LDAP-учётной записи.
func TestResetPassword_NonLocal(t *testing.T) {
	rec := callPw(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery("from accounts where id").WithArgs(pg(otherID)).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(otherID)))
		accountByID(p, otherID, "petrov", "ldap", 0, pgtype.Timestamptz{})
		p.ExpectRollback()
	}, resetURL, `{"new_password":"`+newPW+`"}`)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
}
