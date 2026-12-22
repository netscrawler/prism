package tests

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"prism/internal/api/http/dto"
	"prism/internal/api/http/handlers"
	"prism/internal/auth"
	"prism/internal/auth/ldap"
	"prism/internal/auth/ldap/ldaptest"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Значения ниже задают SQL-запросы и пароль для проверки входа.
const (
	// testPW содержит пароль тестовой учётной записи.
	testPW = "S3cretPassw0rd!"
	// selectQ содержит SQL-шаблон чтения учётной записи по логину.
	selectQ = "from accounts where login"
	// updateQ содержит SQL-шаблон обновления учётной записи после входа.
	updateQ = "update accounts set failed_logins"
	// auditQ содержит SQL-шаблон записи события аудита входа.
	auditQ = "insert into audit_events"
	// loginURL содержит путь HTTP-запроса входа.
	loginURL = "/api/v1/auth/login"
	// testReportTimezone задаёт одну зону для тестов общих ответов Me.
	testReportTimezone = "America/New_York"
)

// testHash хранит хеш тестового пароля.
var testHash string

// TestMain настраивает общие данные и запускает тесты обработчиков входа.
func TestMain(m *testing.M) {
	var err error

	if testHash, err = auth.HashPassword(testPW); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

// errBody представляет JSON-ошибку, проверяемую тестами.
type errBody struct {
	// Code HTTP-код ответа.
	Code int `json:"code"`
	// Message текст ошибки для клиента.
	Message string `json:"message"`
	// Error машинный код ошибки.
	Error string `json:"error"`
	// RequestID идентификатор запроса для диагностики.
	RequestID string `json:"request_id"`
}

// anyArgs создаёт набор совпадателей для аргументов SQL-запроса.
func anyArgs(n int) []any {
	a := make([]any, n)
	for i := range a {
		a[i] = pgxmock.AnyArg()
	}

	return a
}

// call выполняет вход с мок-пулом; setup задаёт ожидания пула.
func call(
	t *testing.T,
	setup func(pgxmock.PgxPoolIface),
	login, password string,
	mod ...func(*http.Request),
) (*httptest.ResponseRecorder, string) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	setup(pool)

	var logs bytes.Buffer

	h := handlers.NewAuthHandler(
		auth.NewLogin(pool),
		auth.NewSessions(pool),
		nil,
		"",
		testReportTimezone,
		true,
		1024,
		slog.New(slog.NewTextHandler(&logs, nil)),
	)
	body, _ := json.Marshal(dto.LoginRequest{Login: login, Password: password})
	req := httptest.NewRequest(http.MethodPost, loginURL, bytes.NewReader(body))
	req.Header.Set(httplib.ContentType, "application/json")

	req.RemoteAddr = "192.0.2.1:1234"

	for _, m := range mod {
		m(req)
	}

	rec := httptest.NewRecorder()
	h.Login(rec, req)

	return rec, logs.String()
}

// selectAccount настраивает строку учётной записи для тестовой проверки входа.
func selectAccount(pool pgxmock.PgxPoolIface, login string) {
	hash := testHash
	pool.ExpectQuery(selectQ).WithArgs(login).WillReturnRows(
		pgxmock.NewRows([]string{
			"id",
			"login",
			"display_name",
			"email",
			"role",
			"source",
			"permissions",
			"password_hash",
			"must_change_password",
			"failed_logins",
			"locked_until",
			"disabled",
			"telegram_linked",
		}).AddRow(
			pgtype.UUID{Bytes: [16]byte{1}, Valid: true}, login, "Ivan",
			"i@x.io", "admin", "local", []string{}, &hash, false, int32(0), pgtype.Timestamptz{}, false, true,
		),
	)
}

// TestLogin_InvalidCredentialsIdentical проверяет одинаковый ответ для неверного логина и пароля.
func TestLogin_InvalidCredentialsIdentical(t *testing.T) {
	unknown, unknownLog := call(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery(selectQ).WithArgs("nobody").WillReturnError(pgx.ErrNoRows)
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, "nobody", testPW)

	wrong, wrongLog := call(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		selectAccount(p, "ivanov")
		p.ExpectExec(updateQ).WithArgs(anyArgs(3)...).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, "ivanov", "S3cretWr0ng!")

	var a, b errBody

	for rec, dst := range map[*httptest.ResponseRecorder]*errBody{
		unknown: &a, wrong: &b,
	} {
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d", rec.Code)
		}

		if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
			t.Fatal(err)
		}
	}

	a.RequestID, b.RequestID = "", ""
	if a != b || a.Error != "invalid_credentials" {
		t.Fatalf("bodies differ: %+v vs %+v", a, b)
	}

	for _, s := range []string{
		unknown.Body.String(), wrong.Body.String(), unknownLog, wrongLog,
	} {
		if strings.Contains(s, testPW) || strings.Contains(s, "S3cretWr0ng!") {
			t.Fatalf("password leaked: %q", s)
		}
	}
}

// expectLogin настраивает ожидания SQL-запроса для login.
func expectLogin(p pgxmock.PgxPoolIface) {
	p.ExpectBegin()
	selectAccount(p, "ivanov")
	p.ExpectExec("update accounts set failed_logins = 0").
		WithArgs(anyArgs(2)...).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	p.ExpectCommit()
}

// credentialAccountRow возвращает доступную локальную учётку под блокировкой выпуска credentials.
func credentialAccountRow() *pgxmock.Rows {
	return pgxmock.NewRows([]string{"source", "role", "disabled", "ad_denied", "ad_checked_at"}).
		AddRow("local", "admin", false, false, pgtype.Timestamptz{})
}

// expectSession ожидает чтение групп и транзакцию Create, при oldHash — замену присланной сессии.
func expectSession(p pgxmock.PgxPoolIface, oldHash []byte) {
	expectNoAccountGroups(p, [16]byte{1})
	p.ExpectBegin()
	p.ExpectQuery("select source, role, disabled, ad_denied, ad_checked_at").
		WithArgs(anyArgs(1)...).
		WillReturnRows(credentialAccountRow())

	if oldHash != nil {
		p.ExpectExec("delete from sessions").
			WithArgs(oldHash, pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
	}

	p.ExpectExec("delete from sessions").WithArgs(anyArgs(3)...).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	p.ExpectQuery("count").WithArgs(anyArgs(1)...).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(0)))
	p.ExpectExec("insert into sessions").WithArgs(anyArgs(8)...).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	p.ExpectCommit()
}

// sessionCookie возвращает сессионную cookie из HTTP-ответа.
func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()

	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}

	t.Fatal("no session cookie")

	return nil
}

// TestLogin_Success проверяет cookie и тело ответа после успешного входа.
func TestLogin_Success(t *testing.T) {
	rec, logs := call(t, func(p pgxmock.PgxPoolIface) {
		expectLogin(p)
		expectSession(p, nil)
	}, "ivanov", testPW)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}

	c := sessionCookie(t, rec)
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" ||
		c.Value == "" {
		t.Fatalf("cookie = %+v", c)
	}

	var me dto.MeResponse

	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatal(err)
	}

	if me.Role != "admin" || !me.TelegramLinked || me.CSRFToken == nil ||
		*me.CSRFToken == "" || me.ReportTimezone != testReportTimezone {
		t.Fatalf("me = %+v", me)
	}

	if strings.Contains(logs, c.Value) {
		t.Fatal("session token leaked to log")
	}
}

// TestLogin_ReplacesPresentedSession проверяет замену предъявленной сессии после входа.
func TestLogin_ReplacesPresentedSession(t *testing.T) {
	// Тестовые константы ниже задают стабильные входные данные сценария.
	// old задаёт старый пароль для проверки смены пароля.
	const old = "old-token"

	rec, _ := call(t, func(p pgxmock.PgxPoolIface) {
		expectLogin(p)
		expectSession(p, auth.HashToken(old))
	}, "ivanov", testPW, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: old})
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}

	if v := sessionCookie(t, rec).Value; v == old {
		t.Fatal("cookie value not rotated")
	}
}

// TestLogin_RejectsAuthorizationHeader проверяет запрет заголовка Authorization на маршруте входа.
func TestLogin_RejectsAuthorizationHeader(t *testing.T) {
	rec, _ := call(
		t,
		func(pgxmock.PgxPoolIface) {},
		"ivanov",
		testPW,
		func(r *http.Request) { r.Header.Set(httplib.Authorization, "Bearer x") },
	)

	var b errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusBadRequest ||
		b.Error != "unsupported_auth_method" {
		t.Fatalf("status = %d, body = %+v", rec.Code, b)
	}
}

// TestLogin_InternalErrorNoLeak проверяет отсутствие внутренних подробностей в ошибке входа.
func TestLogin_InternalErrorNoLeak(t *testing.T) {
	rec, logs := call(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin().WillReturnError(errors.New("db down"))
	}, "ivanov", testPW)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}

	if !strings.Contains(logs, "check credentials") {
		t.Fatalf("error not logged: %q", logs)
	}

	for _, s := range []string{rec.Body.String(), logs} {
		if strings.Contains(s, testPW) || strings.Contains(s, "ivanov") {
			t.Fatalf("secret leaked: %q", s)
		}
	}
}

// ldapLoginResponse выполняет HTTP-вход с подменённым каталогом и БД.
func ldapLoginResponse(
	t *testing.T, directory ldap.Directory, setup func(pgxmock.PgxPoolIface),
) (*httptest.ResponseRecorder, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	setup(pool)

	login := auth.NewLogin(pool)
	login.SetDirectory(directory)

	h := handlers.NewAuthHandler(
		login,
		auth.NewSessions(pool),
		nil,
		"",
		testReportTimezone,
		true,
		1024,
		slog.Default(),
	)
	req := httptest.NewRequest(http.MethodPost, loginURL,
		strings.NewReader(`{"login":"ivanov","password":"secret"}`))
	req.Header.Set(httplib.ContentType, "application/json")

	rec := httptest.NewRecorder()
	h.Login(rec, req)

	return rec, pool
}

// TestLoginLDAPUnavailableStatus проверяет ответ 503 без создания сессии.
func TestLoginLDAPUnavailableStatus(t *testing.T) {
	rec, pool := ldapLoginResponse(
		t,
		&ldaptest.Fake{AuthError: ldap.ErrUnavailable},
		func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(selectQ).
				WithArgs("ivanov").
				WillReturnError(pgx.ErrNoRows)
			p.ExpectRollback()
		},
	)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}

	var body errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if body.Error != "ldap_unavailable" {
		t.Fatalf("error = %q", body.Error)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestLoginLDAPNoRoleDoesNotCreateSession проверяет 401 после верного AD-пароля.
func TestLoginLDAPNoRoleDoesNotCreateSession(t *testing.T) {
	user := ldap.User{
		GUID:  uuid.New(),
		Login: "ivanov",
		DN:    "cn=ivanov,dc=example,dc=com",
	}
	directory := &ldaptest.Fake{
		ByLogin:   map[string]ldap.User{"ivanov": user},
		Passwords: map[string]string{"ivanov": "secret"},
	}
	rec, pool := ldapLoginResponse(t, directory, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery(selectQ).WithArgs("ivanov").WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery("from ldap_mappings_revision where singleton for share").
			WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(int64(1)))
		p.ExpectExec("select pg_advisory_xact_lock").WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		p.ExpectQuery("from accounts where source = 'ldap' and object_guid").
			WithArgs(pgxmock.AnyArg()).WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery("from ldap_tombstones where object_guid").
			WithArgs(pgxmock.AnyArg()).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(false))
		p.ExpectQuery(selectQ).WithArgs("ivanov").WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery("from ldap_mappings order by id").
			WillReturnRows(pgxmock.NewRows([]string{"id"}))
		p.ExpectQuery("insert into accounts").WithArgs(anyArgs(11)...).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).
				AddRow(pgtype.UUID{Bytes: uuid.New(), Valid: true}))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	})

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}

	var body errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if body.Error != "no_role" {
		t.Fatalf("error = %q", body.Error)
	}

	if rec.Header().Get(httplib.SetCookie) != "" {
		t.Fatal("session cookie issued")
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
