package tests

import (
	"encoding/json"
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

// Шаблоны SQL групп; getGrpQ и accGrpsQ объявлены в users_test.go,
// auditQ — в auth_login_test.go. Порядок вызовов внутри транзакции
// проверяется упорядоченными ожиданиями pgxmock.
const (
	// insGrpQ содержит SQL-шаблон создания группы доступа.
	insGrpQ = "insert into access_groups"
	// grpNameQ содержит SQL-шаблон поиска группы по нормализованному имени.
	grpNameQ = "where name_norm"
	// updGrpQ содержит SQL-шаблон изменения группы доступа.
	updGrpQ = "update access_groups"
	// delGrpQ содержит SQL-шаблон удаления группы доступа.
	delGrpQ = "delete from access_groups"
	// listGrpQ содержит SQL-шаблон упорядоченного чтения списка групп.
	listGrpQ = "order by name_norm"
	// grpAccsQ содержит SQL-шаблон чтения учётных записей группы.
	grpAccsQ = "select account_id from account_groups"
	// bumpAccsQ содержит SQL-шаблон обновления версий учётных записей группы.
	bumpAccsQ = "update accounts set revision"
)

// grpID задаёт ID группы доступа для тестов.
var grpID = uuid.MustParse("00000000-0000-0000-0000-00000000f101")

// grpCols — колонки CreateAccessGroup, GetAccessGroupByID и
// UpdateAccessGroup (порядок как в Scan).
var grpCols = []string{
	"id",
	"name",
	"name_norm",
	"created_at",
	"revision",
	"description",
}

// grpRow — строка чтения группы.
func grpRow(name string, rev int64) *pgxmock.Rows {
	return pgxmock.NewRows(grpCols).AddRow(
		pg(grpID), name, strings.ToLower(name),
		pgtype.Timestamptz{Time: time.Unix(0, 0).UTC(), Valid: true}, rev, "",
	)
}

// callGroups вызывает обработчики групп с Principal из контекста (роль —
// из заголовка X-Test-Role, по умолчанию admin): Authenticate заменён
// подстановкой, CSRF — заголовок из sessCSRF.
func callGroups(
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

	h := handlers.NewGroupsHandler(
		auth.NewGroups(pool), 1024, slog.New(slog.DiscardHandler),
	)

	mux := http.NewServeMux()
	reg := func(pattern string, hf http.HandlerFunc) {
		mux.Handle(pattern, wrapGroups(hf))
	}
	reg("GET /api/v1/groups", h.List)
	reg("POST /api/v1/groups", h.Create)
	reg("GET /api/v1/groups/{group_id}", h.Get)
	reg("PUT /api/v1/groups/{group_id}", h.Update)
	reg("DELETE /api/v1/groups/{group_id}", h.Delete)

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

// wrapGroups кладёт Principal в контекст (роль — из заголовка X-Test-Role,
// по умолчанию admin) и ставит RequireSession, как в цепочке сервера.
func wrapGroups(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get(httplib.XTestRole)
		if role == "" {
			role = auth.RoleAdmin
		}

		r = r.WithContext(common.WithSession(r, auth.Principal{
			Method: audit.MethodSession, AccountID: accID, Login: "ivanov",
			Role: role, CSRFToken: sessCSRF,
		}, nil))
		// Цепочка как в сервере: RequireSession, затем CSRF.
		middlewares.RequireSession(middlewares.CSRF("")(next)).ServeHTTP(w, r)
	})
}

// grpIfMatch — заголовок If-Match с ETag группы заданной ревизии.
func grpIfMatch(rev int64) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set(httplib.IfMatch,
			`"`+"group:"+grpID.String()+":"+strconv.FormatInt(rev, 10)+`"`)
	}
}

// editorRole — запрос от роли editor.
func editorRole(
	r *http.Request,
) {
	r.Header.Set(httplib.XTestRole, auth.RoleEditor)
}

// TestGroupsList_Projection проверяет поля группы в HTTP-ответе списка.
func TestGroupsList_Projection(t *testing.T) {
	setup := func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(listGrpQ).WillReturnRows(
			grpRow("Sales", 3),
		)
	}

	// admin: полные объекты с ревизией и датой.
	rec := callGroups(t, setup, http.MethodGet, "/api/v1/groups", "")
	b := rec.Body.String()

	if rec.Code != http.StatusOK ||
		!strings.Contains(b, `"revision":3`) ||
		!strings.Contains(
			b,
			`"created_at"`,
		) || !strings.Contains(b, `"total":1`) {
		t.Fatalf("admin: status=%d body=%s", rec.Code, b)
	}

	// editor: только ID и имя (API-ROLE-05).
	rec = callGroups(t, setup, http.MethodGet, "/api/v1/groups", "",
		editorRole)
	b = rec.Body.String()

	if rec.Code != http.StatusOK || !strings.Contains(b, `"name":"Sales"`) {
		t.Fatalf("editor: status=%d body=%s", rec.Code, b)
	}

	if strings.Contains(b, "revision") || strings.Contains(b, "created_at") {
		t.Fatalf("editor projection leaks fields: %s", b)
	}

	var got struct {
		// Items — элементы страницы ответа.
		Items []map[string]any `json:"items"`
		// Total — общее число элементов списка.
		Total int `json:"total"`
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if got.Total != 1 || len(got.Items) != 1 ||
		got.Items[0]["id"] == "" || got.Items[0]["name"] != "Sales" ||
		len(got.Items[0]) != 2 {
		t.Fatalf("editor items = %+v", got)
	}
}

// expectGroupWrite проверяет повторное чтение прав до изменения группы.
func expectGroupWrite(pool pgxmock.PgxPoolIface) {
	pool.ExpectBegin()
	pool.ExpectQuery("LockAccountForMutation").
		WithArgs(pg(accID)).
		WillReturnRows(
			pgxmock.NewRows([]string{"role", "source", "permissions", "disabled", "must_change_password", "ad_denied", "ad_checked_at"}).
				AddRow("admin", "local", []string{}, false, false, false, pgtype.Timestamptz{}),
		)
}

// TestGroupsCreate_NameTaken проверяет отказ при занятом имени группы.
func TestGroupsCreate_NameTaken(t *testing.T) {
	// Есть "Sales", создаётся "sales": 23505 → 409 name_taken.
	rec := callGroups(t, func(p pgxmock.PgxPoolIface) {
		expectGroupWrite(p)
		p.ExpectQuery(insGrpQ).WithArgs(pgxmock.AnyArg(), "sales", "sales", "").
			WillReturnError(&pgconn.PgError{Code: "23505"})
		p.ExpectRollback()
	}, http.MethodPost, "/api/v1/groups", `{"name":"sales"}`)

	if rec.Code != http.StatusConflict || errCode(t, rec) != "name_taken" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestGroupsCreate_Validation проверяет ошибки проверки полей новой группы.
func TestGroupsCreate_Validation(t *testing.T) {
	for _, name := range []string{"", "   ", strings.Repeat("а", 129)} {
		rec := callGroups(
			t, func(pgxmock.PgxPoolIface) {},
			http.MethodPost, "/api/v1/groups", `{"name":"`+name+`"}`,
		)

		b := rec.Body.String()
		if rec.Code != http.StatusUnprocessableEntity ||
			!strings.Contains(b, "validation_failed") ||
			!strings.Contains(b, `"field":"name"`) {
			t.Fatalf("name %q: status=%d body=%s", name, rec.Code, b)
		}
	}
}

// TestGroupsGet_NotFound проверяет ответ при чтении отсутствующей группы.
func TestGroupsGet_NotFound(t *testing.T) {
	rec := callGroups(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectQuery(getGrpQ).WithArgs(pg(grpID)).
			WillReturnError(pgx.ErrNoRows)
	}, http.MethodGet, "/api/v1/groups/"+grpID.String(), "")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestGroupsUpdate_IfMatch проверяет версию If-Match при обновлении группы.
func TestGroupsUpdate_IfMatch(t *testing.T) {
	body := `{"name":"Support"}`

	// Без If-Match — 428, до транзакции дело не доходит.
	rec := callGroups(
		t, func(pgxmock.PgxPoolIface) {},
		http.MethodPut, "/api/v1/groups/"+grpID.String(), body,
	)
	if rec.Code != http.StatusPreconditionRequired ||
		errCode(t, rec) != "if_match_required" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	// У отсутствующей группы нет ревизии для ETag.
	rec = callGroups(t, func(p pgxmock.PgxPoolIface) {
		expectGroupWrite(p)
		p.ExpectQuery(grpNameQ).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery(getGrpQ).WithArgs(pg(grpID)).
			WillReturnError(pgx.ErrNoRows)
		p.ExpectRollback()
	}, http.MethodPut, "/api/v1/groups/"+grpID.String(), body, grpIfMatch(4))

	if rec.Code != http.StatusNotFound ||
		rec.Header().Get(httplib.HeaderETag) != "" {
		t.Fatalf("status=%d etag=%q body=%s", rec.Code,
			rec.Header().Get(httplib.HeaderETag), rec.Body)
	}

	// Чужая ревизия — 409 version_conflict с актуальным ETag.
	rec = callGroups(t, func(p pgxmock.PgxPoolIface) {
		expectGroupWrite(p)
		p.ExpectQuery(grpNameQ).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery(getGrpQ).WithArgs(pg(grpID)).WillReturnRows(
			grpRow("Sales", 5),
		)
		p.ExpectRollback()
	}, http.MethodPut, "/api/v1/groups/"+grpID.String(), body,
		grpIfMatch(7))

	if rec.Code != http.StatusConflict ||
		errCode(t, rec) != "version_conflict" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}

	want := `"group:` + grpID.String() + `:5"`
	if got := rec.Header().Get(httplib.HeaderETag); got != want {
		t.Fatalf("etag = %q, want %q", got, want)
	}

	// Успех: 200 + новый ETag.
	rec = callGroups(t, func(p pgxmock.PgxPoolIface) {
		expectGroupWrite(p)
		p.ExpectQuery(grpNameQ).WithArgs("support").
			WillReturnError(pgx.ErrNoRows)
		p.ExpectQuery(getGrpQ).WithArgs(pg(grpID)).WillReturnRows(
			grpRow("Sales", 4),
		)
		p.ExpectQuery(updGrpQ).WithArgs(
			pg(grpID), "Support", "support", int64(4), "",
		).WillReturnRows(grpRow("Support", 5))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPut, "/api/v1/groups/"+grpID.String(), body,
		grpIfMatch(4))

	if rec.Code != http.StatusOK ||
		rec.Header().Get(httplib.HeaderETag) != `"group:`+grpID.String()+`:5"` {
		t.Fatalf("status=%d etag=%q body=%s", rec.Code,
			rec.Header().Get(httplib.HeaderETag), rec.Body)
	}

	// Переименование в собственное имя (тот же регистр) — 200, не 409.
	rec = callGroups(t, func(p pgxmock.PgxPoolIface) {
		expectGroupWrite(p)
		p.ExpectQuery(grpNameQ).WithArgs("sales").
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(grpID)))
		p.ExpectQuery(getGrpQ).WithArgs(pg(grpID)).WillReturnRows(
			grpRow("Sales", 4),
		)
		p.ExpectQuery(updGrpQ).WithArgs(
			pg(grpID), "Sales", "sales", int64(4), "",
		).WillReturnRows(grpRow("Sales", 5))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodPut, "/api/v1/groups/"+grpID.String(), `{"name":"Sales"}`,
		grpIfMatch(4))

	if rec.Code != http.StatusOK {
		t.Fatalf("own name: status=%d body=%s", rec.Code, rec.Body)
	}

	// Чужое имя (есть другая группа "sales") — 409 name_taken.
	rec = callGroups(t, func(p pgxmock.PgxPoolIface) {
		expectGroupWrite(p)
		p.ExpectQuery(grpNameQ).WithArgs("sales").
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pg(accID)))
		p.ExpectRollback()
	}, http.MethodPut, "/api/v1/groups/"+grpID.String(), `{"name":"sales"}`,
		grpIfMatch(4))

	if rec.Code != http.StatusConflict || errCode(t, rec) != "name_taken" {
		t.Fatalf("foreign name: status=%d body=%s", rec.Code, rec.Body)
	}
}

// TestGroupsDelete_MembershipDropped проверяет удаление связей группы с пользователями.
func TestGroupsDelete_MembershipDropped(t *testing.T) {
	acc1 := uuid.MustParse("00000000-0000-0000-0000-00000000b101")
	acc2 := uuid.MustParse("00000000-0000-0000-0000-00000000b102")

	// Порядок SQL: ревизия сопоставлений → чтение группы → учётки группы → bump ревизий → удаление
	// (каскад снимает назначение) → аудит с числом учёток.
	rec := callGroups(t, func(p pgxmock.PgxPoolIface) {
		p.ExpectBegin()
		p.ExpectQuery("update ldap_mappings_revision").
			WillReturnRows(pgxmock.NewRows([]string{"revision"}).AddRow(int64(2)))
		p.ExpectQuery(getGrpQ).WithArgs(pg(grpID)).
			WillReturnRows(grpRow("Sales", 3))
		p.ExpectQuery(grpAccsQ).WithArgs(pg(grpID)).
			WillReturnRows(pgxmock.NewRows([]string{"account_id"}).
				AddRow(pg(acc1)).
				AddRow(pg(acc2)))
		p.ExpectExec(bumpAccsQ).WithArgs(pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		p.ExpectExec("LockAccessGroupForDelete").WithArgs(pg(grpID)).
			WillReturnResult(pgxmock.NewResult("SELECT", 1))
		p.ExpectExec("BumpReportsRevisionForGroup").WithArgs(pg(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		p.ExpectExec("BumpDeliveryAccessForGroup").WithArgs(pg(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		p.ExpectExec("BumpSourceAccessForGroup").WithArgs(pg(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		p.ExpectExec("BumpScriptAccessForGroup").WithArgs(pg(grpID)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		p.ExpectExec(delGrpQ).WithArgs(pg(grpID)).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		p.ExpectExec(auditQ).WithArgs(anyArgs(10)...).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		p.ExpectCommit()
	}, http.MethodDelete, "/api/v1/groups/"+grpID.String(), "")

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}
