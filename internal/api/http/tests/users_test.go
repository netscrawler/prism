package tests

import (
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"prism/internal/api/http/common"
	"prism/internal/api/http/handlers"
	"prism/internal/api/http/middlewares"
	"prism/internal/audit"
	"prism/internal/auth"
	"prism/internal/pkg/httplib"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Шаблоны ниже различают SQL-запросы управления пользователями и их группами.
const (
	// lockAccQ содержит SQL-шаблон блокировки учётной записи перед изменением.
	lockAccQ = "select id from accounts where id"
	// getAccUpdQ содержит SQL-шаблон чтения полей учётной записи для изменения.
	getAccUpdQ = "role, source, permissions, password_hash"
	// getAccViewQ содержит SQL-шаблон чтения учётной записи для HTTP-ответа.
	getAccViewQ = "last_login_at, created_at, revision"
	// revQ содержит SQL-шаблон чтения версии учётной записи.
	revQ = "select revision from accounts"
	// accGrpsQ содержит SQL-шаблон чтения групп учётной записи.
	accGrpsQ = "join access_groups g on g.id"
	// getGrpQ содержит SQL-шаблон чтения группы по идентификатору.
	getGrpQ = "from access_groups where id"
	// insAccQ содержит SQL-шаблон создания учётной записи.
	insAccQ = "insert into accounts"
	// delAccQ содержит SQL-шаблон удаления учётной записи.
	delAccQ = "delete from accounts where id"
	// unlockAccQ содержит SQL-шаблон сброса блокировки и счётчика ошибок входа.
	unlockAccQ = "set failed_logins = 0, locked_until = null"
	// delSessAllQ содержит SQL-шаблон удаления всех сессий учётной записи.
	delSessAllQ = "delete from sessions where account_id"
)

// Идентификаторы ниже задают пользователя и группу для проверок доступа.
var (
	// usrID — идентификатор тестовой учётной записи.
	usrID = uuid.MustParse("00000000-0000-0000-0000-00000000acc2")
	// usrGroup — идентификатор тестовой группы пользователя.
	usrGroup = uuid.MustParse("00000000-0000-0000-0000-00000000f101")
)

// updCols — колонки GetAccountByIDForUpdate (порядок как в Scan).
var updCols = []string{
	"id", "login", "display_name", "email", "role", "source",
	"permissions", "password_hash", "must_change_password",
	"failed_logins", "locked_until", "disabled", "telegram_linked",
}

// usrUpdRow — строка GetAccountByIDForUpdate включённой учётки.
func usrUpdRow(
	id uuid.UUID,
	login, source, role string,
) *pgxmock.Rows {
	return pgxmock.NewRows(updCols).AddRow(
		pg(id), login, "Иванов И И", "i@x.io", role, source,
		[]string{}, nil, false, 0, pgtype.Timestamptz{}, false, false,
	)
}

// viewCols — колонки GetAccountByID (порядок как в Scan).
var viewCols = []string{
	"id",
	"login",
	"display_name",
	"email",
	"source",
	"role",
	"permissions",
	"disabled",
	"must_change_password",
	"failed_logins",
	"locked_until",
	"last_login_at",
	"created_at",
	"revision",
	"telegram_linked",
}

// usrViewRow — строка GetAccountByID: включённая editor без входа.
func usrViewRow(
	id uuid.UUID,
	login, source string,
	disabled bool,
	rev int64,
) *pgxmock.Rows {
	return pgxmock.NewRows(viewCols).AddRow(
		pg(id), login, "Иванов И И", "i@x.io", source, "editor",
		[]string{}, disabled, false, 0, pgtype.Timestamptz{},
		pgtype.Timestamptz{},
		pgtype.Timestamptz{Time: time.Unix(0, 0).UTC(), Valid: true},
		rev, false,
	)
}

// callUsers вызывает обработчики учёток под RequireSession с Principal из
// контекста (роль admin): Authenticate заменён подстановкой, CSRF — заголовок
// из sessCSRF. Запрос с Authorization: Bearer идёт от API-токена — так
// проверяется session-only.
func callUsers(
	t *testing.T,
	setup func(pgxmock.PgxPoolIface),
	method, target, body string,
	opts ...func(*http.Request),
) *httptest.ResponseRecorder {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)
	setup(pool)

	s := auth.NewSessions(pool)
	h := handlers.NewUsersHandler(
		auth.NewAdmin(pool), s, 1024, slog.New(slog.DiscardHandler),
	)

	mux := http.NewServeMux()
	reg := func(pattern string, hf http.HandlerFunc) {
		mux.Handle(pattern, wrapUsers(hf))
	}
	reg("GET /api/v1/users", h.List)
	reg("POST /api/v1/users", h.Create)
	reg("GET /api/v1/users/{user_id}", h.Get)
	reg("PUT /api/v1/users/{user_id}", h.Update)
	reg("DELETE /api/v1/users/{user_id}", h.Delete)
	reg("POST /api/v1/users/{user_id}/unlock", h.Unlock)
	reg("DELETE /api/v1/users/{user_id}/sessions", h.EvictSessions)
	reg("GET /api/v1/users/{user_id}/tokens", h.ListUserTokens)
	reg(
		"DELETE /api/v1/users/{user_id}/tokens/{token_id}",
		h.RevokeUserToken,
	)

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set(httplib.ContentType, "application/json")
	req.Header.Set(httplib.XCSRFToken, sessCSRF)

	for _, o := range opts {
		o(req)
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	return rec
}

// wrapUsers кладёт Principal в контекст (по Bearer — метод token) и ставит
// RequireSession, как в цепочке сервера перед RequirePerm.
func wrapUsers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := audit.MethodSession

		if strings.HasPrefix(r.Header.Get(httplib.Authorization), "Bearer ") {
			method = audit.MethodToken
		}

		r = r.WithContext(common.WithSession(r, auth.Principal{
			Method: method, AccountID: accID, Login: "ivanov",
			Role: auth.RoleAdmin, CSRFToken: sessCSRF,
		}, nil))
		// Цепочка как в сервере: RequireSession, затем CSRF.
		middlewares.RequireSession(middlewares.CSRF("")(next)).ServeHTTP(w, r)
	})
}

// ifMatch — заголовок If-Match с ETag учётки заданной ревизии.
func ifMatch(rev int64) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set(httplib.IfMatch,
			`"`+"user:"+usrID.String()+":"+strconv.FormatInt(rev, 10)+`"`)
	}
}

// errCode — kind ошибки из тела ответа.
func errCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	var b errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}

	return b.Error
}

// expectUserMutation проверяет выбор изоляции до блокировки целевой учётки.
func expectUserMutation(p pgxmock.PgxPoolIface) {
	p.ExpectBegin()
	p.ExpectExec("set transaction isolation level read committed").
		WillReturnResult(pgxmock.NewResult("SET", 0))
	p.ExpectQuery(lockAccQ).WithArgs(pg(usrID)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(usrID)))
}

// TestUsersUpdate_LdapImmutable проверяет запрет изменения LDAP-полей пользователя через HTTP.
func TestUsersUpdate_LdapImmutable(t *testing.T) {
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		expectUserMutation(p)
		p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).WillReturnRows(
			usrUpdRow(usrID, "aduser", "ldap", "editor"),
		)
		p.ExpectQuery(revQ).WithArgs(pg(usrID)).WillReturnRows(
			pgxmock.NewRows([]string{"revision"}).AddRow(int64(7)),
		)
		p.ExpectQuery(accGrpsQ).WithArgs(pg(usrID)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
		p.ExpectRollback()
	}, http.MethodPut, "/api/v1/users/"+usrID.String(),
		`{"display_name":"Другой","email":"i@x.io","role":"editor",
		  "permissions":[],"groups":[],"disabled":true}`,
		ifMatch(7))

	if rec.Code != http.StatusUnprocessableEntity ||
		errCode(t, rec) != "ldap_immutable" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestUsersCreate_ViewerPermissions проверяет разрешения создаваемого пользователя с ролью viewer.
func TestUsersCreate_ViewerPermissions(t *testing.T) {
	rec := callUsers(
		t, func(pgxmock.PgxPoolIface) {},
		http.MethodPost, "/api/v1/users",
		`{"login":"petrov","display_name":"Петров П","role":"viewer",
		  "permissions":["publish_reports"],"groups":[],
		  "password":"correct horse battery"}`,
	)

	var body errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusUnprocessableEntity ||
		body.Error != "validation_failed" ||
		body.Message != "invalid permissions" ||
		!strings.Contains(rec.Body.String(), `"field":"permissions"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestUsersCreate_InvalidRoleMessage проверяет сообщение об ошибке для недопустимой роли.
func TestUsersCreate_InvalidRoleMessage(t *testing.T) {
	rec := callUsers(
		t, func(pgxmock.PgxPoolIface) {},
		http.MethodPost, "/api/v1/users",
		`{"login":"petrov","display_name":"Петров П","role":"root",
		  "permissions":[],"groups":[],"password":"correct horse battery"}`,
	)

	var body errBody

	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}

	if rec.Code != http.StatusUnprocessableEntity ||
		body.Error != "validation_failed" ||
		body.Message != "invalid role" ||
		!strings.Contains(rec.Body.String(), `"field":"role"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestUsersCreate_LoginTaken проверяет конфликт при занятом логине.
func TestUsersCreate_LoginTaken(t *testing.T) {
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		// CreateAccount — :one, идёт через QueryRow.
		p.ExpectQuery(insAccQ).WithArgs(anyArgs(9)...).
			WillReturnError(&pgconn.PgError{Code: "23505"})
		p.ExpectRollback()
	}, http.MethodPost, "/api/v1/users",
		`{"login":"petrov","display_name":"Петров П","role":"viewer",
		  "groups":[],"password":"correct horse battery"}`)

	if rec.Code != http.StatusConflict || errCode(t, rec) != "login_taken" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	if strings.Contains(rec.Body.String(), "correct horse battery") {
		t.Fatal("password leaked in response")
	}
}

// TestUsersCreate_UnknownGroup проверяет отказ при неизвестной группе.
func TestUsersCreate_UnknownGroup(t *testing.T) {
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		// Пустой результат: QueryRow.Scan отдаёт pgx.ErrNoRows.
		p.ExpectQuery(getGrpQ).WithArgs(pg(usrGroup)).WillReturnRows(
			pgxmock.NewRows(grpCols),
		)
		p.ExpectRollback()
	}, http.MethodPost, "/api/v1/users",
		`{"login":"petrov","display_name":"Петров П","role":"viewer",
		  "groups":["`+usrGroup.String()+`"],
		  "password":"correct horse battery"}`)

	b := rec.Body.String()
	if rec.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(b, "validation_failed") ||
		!strings.Contains(b, `"field":"groups"`) {
		t.Fatalf("status=%d body=%s", rec.Code, b)
	}
}

// TestUsersDelete_LoginInAudit проверяет логин удалённого пользователя в событии аудита.
func TestUsersDelete_LoginInAudit(t *testing.T) {
	var ev [10]tokArgs

	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		expectUserMutation(p)
		p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).WillReturnRows(
			usrUpdRow(usrID, "petrov", "local", "viewer"),
		)
		p.ExpectExec("update public_links set revoked_at").WithArgs(pg(usrID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		p.ExpectExec("update runs set state = 'cancelled'").WithArgs(pg(usrID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		p.ExpectExec(delAccQ).WithArgs(pg(usrID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec(auditQ).WithArgs(
			&ev[0], &ev[1], &ev[2], &ev[3], &ev[4], &ev[5], &ev[6], &ev[7],
			&ev[8], &ev[9],
		).WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodDelete, "/api/v1/users/"+usrID.String(), "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	// Логин сохраняется в details события account.delete (API-USR-04).
	if got := ev[4].args[0]; got != "account.delete" {
		t.Fatalf("action = %v", got)
	}

	if got := ev[6].args[0]; got != "petrov" {
		t.Fatalf("object_key = %v", got)
	}

	var details map[string]any

	if err := json.Unmarshal(
		ev[8].args[0].([]byte), &details,
	); err != nil {
		t.Fatal(err)
	}

	if details["login"] != "petrov" {
		t.Fatalf("details = %v", details)
	}
}

// TestUsersUpdate_IfMatch проверяет требование версии If-Match при обновлении пользователя.
func TestUsersUpdate_IfMatch(t *testing.T) {
	// Без If-Match — 428, до транзакции дело не доходит.
	rec := callUsers(
		t, func(pgxmock.PgxPoolIface) {},
		http.MethodPut, "/api/v1/users/"+usrID.String(),
		`{"display_name":"И","email":"i@x.io","role":"editor",
		  "permissions":[],"groups":[],"disabled":false}`,
	)
	if rec.Code != http.StatusPreconditionRequired ||
		errCode(t, rec) != "if_match_required" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	// Чужая ревизия — 409 version_conflict с актуальным ETag.
	rec = callUsers(t, func(p pgxmock.PgxPoolIface) {
		expectUserMutation(p)
		p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).WillReturnRows(
			usrUpdRow(usrID, "petrov", "local", "editor"),
		)
		p.ExpectQuery(revQ).WithArgs(pg(usrID)).WillReturnRows(
			pgxmock.NewRows([]string{"revision"}).AddRow(int64(5)),
		)
		p.ExpectRollback()
	}, http.MethodPut, "/api/v1/users/"+usrID.String(),
		`{"display_name":"И","email":"i@x.io","role":"editor",
		  "permissions":[],"groups":[],"disabled":false}`,
		ifMatch(4),
	)

	if rec.Code != http.StatusConflict ||
		errCode(t, rec) != "version_conflict" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	want := `"user:` + usrID.String() + `:5"`
	if got := rec.Header().Get(httplib.HeaderETag); got != want {
		t.Fatalf("etag = %q, want %q", got, want)
	}
}

// TestUsersList_Filters проверяет фильтрацию списка пользователей.
func TestUsersList_Filters(t *testing.T) {
	tests := []struct {
		// name — название проверяемого сценария.
		name string
		// query — параметр поискового запроса.
		query string
		// kind — ожидаемый тип ошибки.
		kind string
	}{
		{"unknown filter", "?bogus=1", "unknown_filter"},
		{"invalid role", "?role=boss", "invalid_query"},
		{"invalid source", "?source=ad", "invalid_query"},
		{"invalid disabled", "?disabled=yes", "invalid_query"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// Ни один фильтр не доходит до БД.
			rec := callUsers(
				t, func(pgxmock.PgxPoolIface) {},
				http.MethodGet, "/api/v1/users"+tc.query, "",
			)

			if rec.Code != http.StatusBadRequest || errCode(t, rec) != tc.kind {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
			}
		})
	}
}

// TestUsersList_QReachesSQL — свободный поиск q доходит до запросов счёта
// и списка учёток (регрессия: фильтр принимался, но не применялся).
func TestUsersList_QReachesSQL(t *testing.T) {
	rec := callUsers(
		t, func(p pgxmock.PgxPoolIface) {
			p.ExpectQuery("count\\(\\*\\)\\s+from\\s+accounts\\s+where").
				WithArgs(
					strPtrIs("pet"), nilArg(), strPtrIs("viewer"), nilArg(),
				).
				WillReturnRows(
					pgxmock.NewRows([]string{"count"}).AddRow(int64(1)),
				)
			p.ExpectQuery("order by login").WithArgs(
				strPtrIs("pet"), nilArg(), strPtrIs("viewer"), nilArg(),
				int32(0), int32(50),
			).WillReturnRows(
				usrViewRow(usrID, "petrov", "local", false, 1),
			)
			p.ExpectQuery(accGrpsQ).WithArgs([]pgtype.UUID{pg(usrID)}).
				WillReturnRows(pgxmock.NewRows([]string{"account_id", "id", "name"}))
		},
		http.MethodGet, "/api/v1/users?q=pet&role=viewer", "",
	)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	var list struct {
		// Items — элементы страницы ответа.
		Items []map[string]any `json:"items"`
		// Total — общее число элементов списка.
		Total int `json:"total"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}

	if list.Total != 1 || len(list.Items) != 1 ||
		list.Items[0]["login"] != "petrov" {
		t.Fatalf("list = %+v", list)
	}
}

// argMatch адаптирует предикат в pgxmock.Argument.
type argMatch struct {
	// f функция проверки аргумента.
	f func(any) bool
}

// Match проверяет аргумент SQL-вызова в тесте.
func (m argMatch) Match(v any) bool { return m.f(v) }

// strPtrIs — аргумент *string равен want.
func strPtrIs(want string) pgxmock.Argument {
	return argMatch{func(v any) bool {
		s, ok := v.(*string)

		return ok && s != nil && *s == want
	}}
}

// nilArg — аргумент-указатель равен nil.
func nilArg() pgxmock.Argument {
	return argMatch{func(v any) bool {
		switch t := v.(type) {
		case nil:
			return true
		case *string:
			return t == nil
		case *bool:
			return t == nil
		default:
			return false
		}
	}}
}

// TestUsersUnlock проверяет снятие блокировки пользователя.
func TestUsersUnlock(t *testing.T) {
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).WillReturnRows(
			usrUpdRow(usrID, "petrov", "local", "viewer"),
		)
		p.ExpectExec(unlockAccQ).WithArgs(pg(usrID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPost, "/api/v1/users/"+usrID.String()+"/unlock", "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestUsersEvictSessions проверяет порядок SQL завершения всех сессий
// учётки и session-only: по Bearer — 403 session_required без единого
// запроса к БД.
func TestUsersEvictSessions(t *testing.T) {
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).WillReturnRows(
			usrUpdRow(usrID, "petrov", "local", "viewer"),
		)
		p.ExpectExec(delSessAllQ).WithArgs(pg(usrID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 2))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodDelete, "/api/v1/users/"+usrID.String()+"/sessions", "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	// API-токен не управляет сессиями (API-AUTH-05).
	bearer := func(r *http.Request) {
		r.Header.Set(httplib.Authorization, "Bearer api_secret")
	}

	rec = callUsers(
		t, func(pgxmock.PgxPoolIface) {}, http.MethodDelete,
		"/api/v1/users/"+usrID.String()+"/sessions", "", bearer,
	)

	if rec.Code != http.StatusForbidden ||
		errCode(t, rec) != "session_required" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestUsersTokens_ForeignAccount проверяет запрет чтения токенов чужой учётной записи.
func TestUsersTokens_ForeignAccount(t *testing.T) {
	tokID := uuid.MustParse("00000000-0000-0000-0000-00000000f201")

	// Список токенов чужой учётки — 200.
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(getAccViewQ).WithArgs(pg(usrID)).WillReturnRows(
			usrViewRow(usrID, "petrov", "local", false, 1),
		)
		p.ExpectQuery(accGrpsQ).WithArgs(pg(usrID)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
		p.ExpectQuery(listTokQ).WithArgs(pg(usrID)).WillReturnRows(
			pgxmock.NewRows([]string{
				"id", "name", "prefix", "created_at", "expires_at",
				"last_used_at",
			}).AddRow(pg(tokID), "ci", "api_abcdefgh",
				time.Unix(0, 0).UTC(), time.Unix(0, 0).UTC(),
				pgtype.Timestamptz{}),
		)
	}, http.MethodGet, "/api/v1/users/"+usrID.String()+"/tokens", "")

	b := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(b, "api_abcdefgh") ||
		!strings.Contains(b, `"total":1`) {
		t.Fatalf("status=%d body=%s", rec.Code, b)
	}

	// Отзыв чужого токена — 204.
	rec = callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery(getTokQ).WithArgs(pg(tokID), pg(usrID)).WillReturnRows(
			pgxmock.NewRows([]string{"id", "revoked_at"}).
				AddRow(pg(tokID), pgtype.Timestamptz{}),
		)
		p.ExpectExec(revokeTokQ).
			WithArgs(pg(tokID), pg(usrID), pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodDelete,
		"/api/v1/users/"+usrID.String()+"/tokens/"+tokID.String(), "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	// Неизвестный токен или учётка — 404.
	rec = callUsers(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery(getTokQ).WithArgs(pg(tokID), pg(usrID)).
			WillReturnError(pgx.ErrNoRows)
		p.ExpectCommit()
	}, http.MethodDelete,
		"/api/v1/users/"+usrID.String()+"/tokens/"+tokID.String(), "")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestUsersUpdate_Incomplete проверяет отказ до записи даже для пустых значений.
func TestUsersUpdate_Incomplete(t *testing.T) {
	const fields = `"display_name":"","email":"","role":"viewer","permissions":[],"groups":[]`

	for _, body := range []string{
		`{}`, `{"disabled":null}`, `{"disabled":false,"email":null}`,
		`{"disabled":true,"email":""}`, `{` + fields + `}`, `{` + fields + `,"disabled":null}`,
		`{"display_name":"","email":"","role":"viewer","permissions":[],"disabled":true}`,
	} {
		rec := callUsers(t, func(pgxmock.PgxPoolIface) {},
			http.MethodPut, "/api/v1/users/"+usrID.String(), body, ifMatch(7))
		if rec.Code != http.StatusUnprocessableEntity ||
			errCode(t, rec) != "validation_failed" {
			t.Errorf("%s: status=%d body=%s", body, rec.Code, rec.Body)
		}
	}
}

// TestUsersUpdate_StatusOnly проверяет отказ без записи для local и при конфликте LDAP.
func TestUsersUpdate_StatusOnly(t *testing.T) {
	for _, tc := range []struct {
		source   string
		revision int64
		status   int
		kind     string
	}{
		{"local", 7, http.StatusUnprocessableEntity, "validation_failed"},
		{"ldap", 6, http.StatusConflict, "version_conflict"},
	} {
		rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
			expectUserMutation(p)
			p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).
				WillReturnRows(usrUpdRow(usrID, "user", tc.source, "editor"))
			p.ExpectQuery(revQ).WithArgs(pg(usrID)).WillReturnRows(
				pgxmock.NewRows([]string{"revision"}).AddRow(int64(7)))
			p.ExpectRollback()
		}, http.MethodPut, "/api/v1/users/"+usrID.String(), `{"disabled":true}`, ifMatch(tc.revision))

		if rec.Code != tc.status || errCode(t, rec) != tc.kind {
			t.Errorf("%s: status=%d body=%s", tc.source, rec.Code, rec.Body)
		}
	}
}

// TestUsersUpdate_EnableLDAPWithoutRole проверяет включение без выдачи доступа.
func TestUsersUpdate_EnableLDAPWithoutRole(t *testing.T) {
	rec := callUsers(t, func(p pgxmock.PgxPoolIface) {
		expectUserMutation(p)
		p.ExpectQuery(getAccUpdQ).WithArgs(pg(usrID)).WillReturnRows(
			pgxmock.NewRows(updCols).
				AddRow(pg(usrID), "user", "Name", "i@x.io", "none", "ldap",
					[]string{}, nil, false, 0, pgtype.Timestamptz{}, true, false),
		)
		p.ExpectQuery(revQ).WithArgs(pg(usrID)).WillReturnRows(
			pgxmock.NewRows([]string{"revision"}).AddRow(int64(7)))
		p.ExpectQuery(accGrpsQ).WithArgs(pg(usrID)).
			WillReturnRows(pgxmock.NewRows([]string{"id", "name"}))
		p.ExpectQuery("set display_name").
			WithArgs(pg(usrID), "Name", "i@x.io", "none",
				[]string{}, false, int64(7)).
			WillReturnRows(
				pgxmock.NewRows([]string{"revision"}).AddRow(int64(8)))
		p.ExpectQuery("must_change_password, failed_logins").
			WithArgs(pg(usrID)).
			WillReturnRows(
				pgxmock.NewRows(viewCols).
					AddRow(pg(usrID), "user", "Name", "i@x.io", "ldap", "none",
						[]string{}, false, false, 0, pgtype.Timestamptz{}, pgtype.Timestamptz{},
						pgtype.Timestamptz{}, int64(8), false),
			)
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPut, "/api/v1/users/"+usrID.String(), `{"disabled":false}`, ifMatch(7))
	if rec.Code != http.StatusOK ||
		rec.Header().Get(httplib.HeaderETag) != `"user:`+usrID.String()+`:8"` ||
		!strings.Contains(rec.Body.String(), `"role":"none"`) ||
		!strings.Contains(rec.Body.String(), `"disabled":false`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}
