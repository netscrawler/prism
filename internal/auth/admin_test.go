package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"prism/internal/audit"
	"prism/internal/db/sqlcgen"
	"prism/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы ниже задают SQL-операции изменения учётных записей в тестах.
const (
	// Порядок вызовов внутри транзакции проверяется упорядоченными
	// ожиданиями pgxmock: шаблоны не пересекаются между запросами.
	// lockAccSQL — LockAccount; revSQL — GetAccountRevision;
	// lockAdminsSQL — LockEnabledLocalAdmins; countAdminsSQL —
	// CountEnabledLocalAdmins; updAccSQL — UpdateAccountByAdmin;
	// delAccSQL — DeleteAccount; delAccGrpSQL — DeleteAccountGroups;
	// addAccGrpSQL — AddAccountGroup; accGrpsSQL — ListAccountGroups;
	// getAccSQL — GetAccountByID и ListAccounts; countAccSQL —
	// CountAccounts; listAccSQL — ListAccounts.
	lockAccSQL = "select id from accounts where id"
	// revSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	revSQL = "select revision from accounts"
	// lockAdminsSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	lockAdminsSQL = `select pg_advisory_xact_lock\(1381322323, 4\)`
	// countAdminsSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	countAdminsSQL = `select count\(\*\) from accounts where source`
	// updAccSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	updAccSQL = "set display_name"
	// delAccSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delAccSQL = "delete from accounts where id"
	// delAccGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delAccGrpSQL = "delete from account_groups"
	// addAccGrpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	addAccGrpSQL = "insert into account_groups"
	// accGrpsSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	accGrpsSQL = "join access_groups g on g.id"
	// getAccSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	getAccSQL = "must_change_password, failed_logins"
	// countAccSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	countAccSQL = "from accounts\\s+where \\(\\$1::text is null"
	// listAccSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	listAccSQL = "order by login"
)

// Идентификаторы ниже задают учётные записи для проверок действий администратора.
var (
	// admG0 — фиксированный идентификатор тестовой записи.
	admG0 = uuid.MustParse("00000000-0000-0000-0000-00000000f001")
	// admG1 — фиксированный идентификатор тестовой записи.
	admG1 = uuid.MustParse("00000000-0000-0000-0000-00000000f002")
	// admG2 — фиксированный идентификатор тестовой записи.
	admG2 = uuid.MustParse("00000000-0000-0000-0000-00000000f003")
	// admB — фиксированный идентификатор тестовой записи.
	admB = uuid.MustParse("00000000-0000-0000-0000-00000000b002")
	// admC — фиксированный идентификатор тестовой записи.
	admC = uuid.MustParse("00000000-0000-0000-0000-00000000c003")
)

// newAdmin создаёт сервис администратора с заглушкой PostgreSQL.
func newAdmin(t *testing.T) (*Admin, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	a := NewAdmin(pool)

	a.now = func() time.Time { return testNow }

	return a, pool
}

// adminCtx — ctx с актором-админом: аудит требует актора в контексте.
func adminCtx() context.Context {
	return audit.WithActor(context.Background(), audit.Actor{
		ID: pwAdmin, Login: "admin", IP: testIP, Method: audit.MethodSession,
	})
}

// accCols — колонки GetAccountByIDForUpdate (порядок как в Scan).
var accCols = []string{
	"id", "login", "display_name", "email", "role", "source",
	"permissions", "password_hash", "must_change_password",
	"failed_logins", "locked_until", "disabled", "telegram_linked",
}

// accRow — строка GetAccountByIDForUpdate включённой учётки.
func accRow(
	id uuid.UUID,
	login, source, role string,
	perms []string,
) *pgxmock.Rows {
	return accRowD(id, login, source, role, perms, false)
}

// accRowD — строка GetAccountByIDForUpdate с заданным флагом disabled
// (сценарий включения учётки).
func accRowD(
	id uuid.UUID,
	login, source, role string,
	perms []string,
	disabled bool,
) *pgxmock.Rows {
	return pgxmock.NewRows(accCols).AddRow(
		pgID(id), login, "Иванов И И", "i@x.io", role, source,
		perms, nil, false, 0, pgtype.Timestamptz{}, disabled, false,
	)
}

// viewCols — колонки GetAccountByID и ListAccounts (порядок как в Scan).
func viewCols() []string {
	return []string{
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
}

// accViewRow — одна строка GetAccountByID после обновления; роль editor:
// все сценарии обновления в этом пакете понижают или оставляют editor.
func accViewRow(
	id uuid.UUID,
	login, source string,
	perms []string,
	disabled bool,
	rev int64,
) *pgxmock.Rows {
	return pgxmock.NewRows(viewCols()).AddRow(
		pgID(id), login, "Иванов И И", "i@x.io", source, "editor",
		perms, disabled, false, 0,
		pgtype.Timestamptz{}, ts(0), ts(0), rev, false,
	)
}

// groupRows — строки ListAccountGroups: id и имя.
func groupRows(ids ...uuid.UUID) *pgxmock.Rows {
	r := pgxmock.NewRows([]string{"id", "name"})

	for i, id := range ids {
		r.AddRow(pgID(id), fmt.Sprintf("group-%d", i))
	}

	return r
}

// revRow — собирает тестовую строку rev row.
func revRow(rev int64) *pgxmock.Rows {
	return pgxmock.NewRows([]string{"revision"}).AddRow(rev)
}

// countRow — собирает тестовую строку count row.
func countRow(n int64) *pgxmock.Rows {
	return pgxmock.NewRows([]string{"count"}).AddRow(n)
}

// expectLockAcc ожидает Begin и блокировку учётки.
func expectLockAcc(pool pgxmock.PgxPoolIface, id uuid.UUID) {
	pool.ExpectBegin()
	pool.ExpectExec("set transaction isolation level read committed").
		WillReturnResult(pgxmock.NewResult("SET", 0))
	pool.ExpectQuery(lockAccSQL).WithArgs(pgID(id)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgID(id)))
}

// expectUpdateBase ожидает чтение учётки, ревизию, старые группы,
// блокировку админов, обновление и замену групп.
func expectUpdateBase(
	pool pgxmock.PgxPoolIface,
	row *pgxmock.Rows,
	oldRev, newRev int64,
) {
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(row)
	pool.ExpectQuery(revSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(oldRev))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectExec(lockAdminsSQL).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), oldRev,
	).WillReturnRows(revRow(newRev))
	pool.ExpectExec(delAccGrpSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
}

// demoteP — понижение роли local-admin с заданной ревизией.
func demoteP(rev int64) AdminUpdate {
	return AdminUpdate{
		ExpectedRevision: rev, DisplayName: "Иванов И И", Email: "i@x.io",
		Role: RoleEditor,
	}
}

// linksStub — подставной PublicLinkRevoker: считает вызовы и запоминает
// учётки; err != nil — отвечает ошибкой (проверка порядка отзыва в Delete).
type linksStub struct {
	// calls — число вызовов тестового сервиса.
	calls int
	// ids — идентификаторы, ожидаемые в тесте.
	ids []uuid.UUID
	// err — ошибка тестового отзыва.
	err error
}

// RevokeAccountLinks фиксирует удаление кодов привязки при отзыве доступа к учётной записи.
func (l *linksStub) RevokeAccountLinks(
	_ context.Context, _ *sqlcgen.Queries, accountID uuid.UUID,
) (int, error) {
	l.calls++

	l.ids = append(l.ids, accountID)

	return 2, l.err
}

// withLinksStub подменяет Admin'у revoker на CredentialRevoker со
// счётчиком публичных ссылок; поле unexported — тест меняет его напрямую.
func withLinksStub(a *Admin, err error) *linksStub {
	links := &linksStub{err: err}

	r := NewCredentialRevoker(func() time.Time { return testNow })

	r.PublicLinks = links
	a.revoker = r

	return links
}

// TestAdminUpdate_DemoteLastAdmin проверяет запрет понижения последнего администратора.
func TestAdminUpdate_DemoteLastAdmin(t *testing.T) {
	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	expectUpdateBase(
		pool,
		accRow(pwTarget, "target", "local", "admin", []string{}),
		5, 6,
	)
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(0))
	pool.ExpectRollback()

	_, err := a.Update(adminCtx(), pwAdmin, pwTarget, demoteP(5))
	if !errors.Is(err, ErrLastLocalAdmin) {
		t.Fatalf("err = %v", err)
	}

	// UPDATE выполнен и откачен: чтение ответа и аудит не выполнялись.
	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_DisableLastAdmin проверяет запрет отключения последнего администратора.
func TestAdminUpdate_DisableLastAdmin(t *testing.T) {
	a, pool := newAdmin(t)

	p := demoteP(5)

	p.Role = RoleAdmin
	p.Disabled = true

	expectLockAcc(pool, pwTarget)
	expectUpdateBase(
		pool,
		accRow(pwTarget, "target", "local", "admin", []string{}),
		5, 6,
	)
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(0))
	pool.ExpectRollback()

	if _, err := a.Update(adminCtx(), pwAdmin, pwTarget, p); !errors.Is(
		err,
		ErrLastLocalAdmin,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_DemoteNotLast проверяет понижение администратора при наличии другого администратора.
func TestAdminUpdate_DemoteNotLast(t *testing.T) {
	a, pool := newAdmin(t)

	// Публикация сохраняется за editor: отзыва ссылок быть не должно.
	links := withLinksStub(a, nil)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "admin", []string{}),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows(admG0))
	pool.ExpectExec(lockAdminsSQL).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		[]string{"publish_reports"}, false, int64(5),
	).WillReturnRows(revRow(6))
	// Проверка существования новых групп перед записью (неизвестный ID — 422).
	pool.ExpectQuery(getGrpSQL).WithArgs(pgID(admG1)).
		WillReturnRows(grpRow(admG1, "group-1", 1))
	pool.ExpectQuery(getGrpSQL).WithArgs(pgID(admG2)).
		WillReturnRows(grpRow(admG2, "group-2", 1))
	pool.ExpectExec(delAccGrpSQL).WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec(addAccGrpSQL).WithArgs(pgID(pwTarget), pgID(admG1)).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec(addAccGrpSQL).WithArgs(pgID(pwTarget), pgID(admG2)).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows(admG1, admG2))
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(1))
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accViewRow(pwTarget, "target", "local",
			[]string{"publish_reports"}, false, 6),
	)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"target", "success",
		details{
			"role": map[string]any{"new": "editor", "old": "admin"},
			"permissions": map[string]any{
				"new": []string{"publish_reports"}, "old": []string{},
			},
			"groups": map[string]any{
				"new": []string{admG1.String(), admG2.String()},
				"old": []string{admG0.String()},
			},
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	p := demoteP(5)

	p.Permissions = []string{"publish_reports"}
	p.GroupIDs = []uuid.UUID{admG1, admG2}

	out, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if out.Revision != 6 || out.Role != RoleEditor || out.Login != "target" {
		t.Fatalf("out = %+v", out)
	}

	if !slices.Equal(out.Permissions, []string{"publish_reports"}) {
		t.Fatalf("permissions = %v", out.Permissions)
	}

	if len(out.Groups) != 2 ||
		out.Groups[0].ID != admG1 || out.Groups[0].Name != "group-0" ||
		out.Groups[1].ID != admG2 {
		t.Fatalf("groups = %+v", out.Groups)
	}

	if links.calls != 0 {
		t.Fatalf("public links revoked %d times", links.calls)
	}
}

// TestAdminDelete_LastAdmin проверяет запрет удаления последнего администратора.
func TestAdminDelete_LastAdmin(t *testing.T) {
	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "admin", []string{}),
	)
	pool.ExpectExec(lockAdminsSQL).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	pool.ExpectExec("update public_links set revoked_at").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec("update runs set state").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec(delAccSQL).WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(0))
	pool.ExpectRollback()

	if err := a.Delete(adminCtx(), pwAdmin, pwTarget); !errors.Is(
		err,
		ErrLastLocalAdmin,
	) {
		t.Fatalf("err = %v", err)
	}

	// DELETE выполнен и откачен, аудит не писался.
	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminDelete_NotLast проверяет удаление администратора при наличии другого администратора.
func TestAdminDelete_NotLast(t *testing.T) {
	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "admin", []string{}),
	)
	pool.ExpectExec(lockAdminsSQL).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
	pool.ExpectExec("update public_links set revoked_at").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec("update runs set state").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec(delAccSQL).WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.delete", "account",
		"target", "success",
		details{
			"login": "target", "public_links": 0, "role": "admin",
			"source": "local",
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if err := a.Delete(adminCtx(), pwAdmin, pwTarget); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminDelete_NotAdmin проверяет удаление пользователя без роли администратора.
func TestAdminDelete_NotAdmin(t *testing.T) {
	a, pool := newAdmin(t)

	// Viewer не охраняется инвариантом: блокировки админов нет.
	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "viewer", []string{}),
	)
	pool.ExpectExec("update public_links set revoked_at").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec("update runs set state").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec(delAccSQL).WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.delete", "account",
		"target", "success",
		details{
			"login": "target", "public_links": 0, "role": "viewer",
			"source": "local",
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if err := a.Delete(adminCtx(), pwAdmin, pwTarget); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminDelete_Self проверяет запрет удаления собственной учётной записи.
func TestAdminDelete_Self(t *testing.T) {
	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "admin", []string{}),
	)
	pool.ExpectRollback()

	if err := a.Delete(adminCtx(), pwTarget, pwTarget); !errors.Is(
		err,
		ErrSelfModification,
	) {
		t.Fatalf("err = %v", err)
	}

	// До удаления и блокировки админов дело не дошло.
	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminDelete_NotFound проверяет ответ при удалении отсутствующей учётной записи.
func TestAdminDelete_NotFound(t *testing.T) {
	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnError(pgx.ErrNoRows)
	pool.ExpectRollback()

	if err := a.Delete(adminCtx(), pwAdmin, pwTarget); !errors.Is(
		err,
		models.ErrNotFound,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_Self проверяет ограничения изменения собственной учётной записи.
func TestAdminUpdate_Self(t *testing.T) {
	for _, tc := range []struct {
		// name — проверяемое изменение своей учётной записи.
		name string
		// p — новые значения учётной записи.
		p AdminUpdate
	}{
		{"self role change", AdminUpdate{
			ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
			Role: RoleEditor,
		}},
		{"self disable", AdminUpdate{
			ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
			Role: RoleAdmin, Disabled: true,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, pool := newAdmin(t)

			expectLockAcc(pool, pwTarget)
			pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).
				WillReturnRows(
					accRow(pwTarget, "target", "local", "admin", []string{}),
				)
			pool.ExpectQuery(revSQL).WithArgs(pgxmock.AnyArg()).
				WillReturnRows(revRow(5))
			pool.ExpectRollback()

			if _, err := a.Update(
				adminCtx(), pwTarget, pwTarget, tc.p,
			); !errors.Is(err, ErrSelfModification) {
				t.Fatalf("err = %v", err)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestAdminUpdate_LdapOnlyDisabled проверяет отключение LDAP-учётной записи без локального пароля.
func TestAdminUpdate_LdapOnlyDisabled(t *testing.T) {
	p := AdminUpdate{
		ExpectedRevision: 7,
		DisplayName:      "Иванов И И",
		Email:            "i@x.io",
		Role:             RoleEditor,
		Permissions:      []string{"publish_reports"},
		Disabled:         true,
		GroupIDs:         []uuid.UUID{admG0},
	}

	t.Run("full", func(t *testing.T) { checkLDAPDisable(t, p) })
	t.Run("status", func(t *testing.T) {
		checkLDAPDisable(
			t,
			AdminUpdate{
				ExpectedRevision: 7,
				LDAPStatusOnly:   true,
				Disabled:         true,
			},
		)
	})
}

// checkLDAPDisable проверяет сохранение полей и групп, отзывы и диф аудита.
func checkLDAPDisable(t *testing.T, p AdminUpdate) {
	t.Helper()

	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(
			pwTarget,
			"aduser",
			"ldap",
			"editor",
			[]string{"publish_reports"},
		),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(7))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows(admG0))
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		[]string{"publish_reports"}, true, int64(7),
	).WillReturnRows(revRow(8))
	// Отключение отзывает сессии, API-токены и код привязки.
	pool.ExpectExec("update runs set state = 'cancelled'").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectRevokeAll(pool, pwTarget, 1, 2, 0)
	pool.ExpectExec("update public_links set revoked_at").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accViewRow(pwTarget, "aduser", "ldap",
			[]string{"publish_reports"}, true, 8),
	)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"aduser", "success",
		details{
			"disabled": map[string]any{"new": true, "old": false},
			"sessions": 1, "api_tokens": 2, "link_codes": 0,
			"public_links": 0,
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	out, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if !out.Disabled || out.Source != "ldap" || out.Revision != 8 ||
		len(out.Groups) != 1 || out.Groups[0].ID != admG0 {
		t.Fatalf("out = %+v", out)
	}
}

// TestAdminUpdate_LdapImmutable проверяет запрет изменения полей LDAP-учётной записи.
func TestAdminUpdate_LdapImmutable(t *testing.T) {
	for _, tc := range []struct {
		// name — поле LDAP-учётки, которое пытается изменить администратор.
		name string
		// mut меняет защищённое поле в запросе.
		mut func(p *AdminUpdate)
	}{
		{"role", func(p *AdminUpdate) { p.Role = RoleViewer }},
		{"display_name", func(p *AdminUpdate) { p.DisplayName = "Другой" }},
		{"email", func(p *AdminUpdate) { p.Email = "other@x.io" }},
		{"permissions", func(p *AdminUpdate) {
			p.Permissions = []string{"manage_delivery"}
		}},
		{"groups", func(p *AdminUpdate) {
			p.GroupIDs = []uuid.UUID{{}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, pool := newAdmin(t)

			expectLockAcc(pool, pwTarget)
			pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).
				WillReturnRows(
					accRow(pwTarget, "aduser", "ldap", "editor", []string{}),
				)
			pool.ExpectQuery(revSQL).WithArgs(pgxmock.AnyArg()).
				WillReturnRows(revRow(7))
			pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
				WillReturnRows(groupRows())
			pool.ExpectRollback()

			// Без полномочий: иначе проверка полномочий сработает раньше
			// ldap-проверки (полномочия назначаются только editor).
			p := AdminUpdate{
				ExpectedRevision: 7, DisplayName: "Иванов И И", Email: "i@x.io",
				Role: RoleEditor, Disabled: true,
			}
			tc.mut(&p)

			if _, err := a.Update(
				adminCtx(), pwAdmin, pwTarget, p,
			); !errors.Is(err, ErrLdapImmutable) {
				t.Fatalf("err = %v", err)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestAdminUpdate_UnknownGroup — несуществующий ID группы в полной замене
// даёт 422 по полю groups, а не FK-нарушение из БД.
func TestAdminUpdate_UnknownGroup(t *testing.T) {
	a, pool := newAdmin(t)
	unknown := uuid.MustParse("00000000-0000-0000-0000-00000000beef")

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "editor", []string{}),
	)
	pool.ExpectQuery(revSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		[]string{}, false, int64(5),
	).WillReturnRows(revRow(6))
	pool.ExpectQuery(getGrpSQL).WithArgs(pgID(admG1)).
		WillReturnRows(grpRow(admG1, "group-1", 1))
	pool.ExpectQuery(getGrpSQL).WithArgs(pgID(unknown)).
		WillReturnRows(pgxmock.NewRows(grpCols))
	pool.ExpectRollback()

	p := AdminUpdate{
		ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
		Role: RoleEditor, GroupIDs: []uuid.UUID{admG1, unknown},
	}

	_, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)

	var verr *ValidationError

	if !errors.As(err, &verr) {
		t.Fatalf("err = %v", err)
	}

	if verr.Field != "groups" || verr.Code != "unknown" {
		t.Fatalf("validation error = %+v", verr)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestDedupIDs — повторяющиеся ID групп не доходят до записей в БД.
func TestDedupIDs(t *testing.T) {
	g1, g2 := uuid.New(), uuid.New()

	for _, tc := range []struct {
		// in — список идентификаторов с возможными повторами.
		in []uuid.UUID
		// want — ожидаемый список без повторов.
		want []uuid.UUID
	}{
		{nil, nil},
		{[]uuid.UUID{g1}, []uuid.UUID{g1}},
		{[]uuid.UUID{g1, g1, g2, g1}, []uuid.UUID{g1, g2}},
	} {
		if got := dedupIDs(tc.in); !slices.Equal(got, tc.want) {
			t.Fatalf("dedupIDs(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

// TestAdminUpdate_VersionConflict проверяет конфликт версии при изменении учётной записи.
func TestAdminUpdate_VersionConflict(t *testing.T) {
	a, pool := newAdmin(t)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "admin", []string{}),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectRollback()

	p := demoteP(5)

	p.ExpectedRevision = 4

	_, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)

	var vc *models.VersionConflictError

	if !errors.As(err, &vc) || vc.Current != 5 {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_UnknownRole проверяет отказ для неизвестной роли.
func TestAdminUpdate_UnknownRole(t *testing.T) {
	a, pool := newAdmin(t)

	p := demoteP(5)

	p.Role = "boss"

	_, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)

	var verr *ValidationError

	if !errors.As(err, &verr) || verr.Field != "role" {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_PermissionsValidation проверяет допустимость разрешений при изменении учётной записи.
func TestAdminUpdate_PermissionsValidation(t *testing.T) {
	a, pool := newAdmin(t)

	// Полномочия назначаются только editor.
	p := demoteP(5)

	p.Role = RoleAdmin
	p.Permissions = []string{"publish_reports"}

	_, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)

	var verr *ValidationError

	if !errors.As(err, &verr) || verr.Field != "permissions" {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_ConcurrentDemotions проверяет порядок SQL и откат второго
// понижения. Саму гонку воспроизводит [TestPostgresAdminConcurrentDemotions].
func TestAdminUpdate_ConcurrentDemotions(t *testing.T) {
	a, pool := newAdmin(t)

	// Включённые local-admin: B и C (актор — ldap-админ, сам не local).
	ctx := adminCtx()

	// Первый вызов: B понижен, остался один включённый admin — успех.
	expectLockAcc(pool, admB)
	expectUpdateBase(
		pool,
		accRow(admB, "beta", "local", "admin", []string{}),
		3, 4,
	)
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(1))
	pool.ExpectExec("update public_links set revoked_at").WithArgs(pgID(admB)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(accViewRow(admB, "beta", "local", []string{}, false, 4))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"beta", "success",
		details{
			"role":         map[string]any{"new": "editor", "old": "admin"},
			"public_links": 0,
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if _, err := a.Update(ctx, pwAdmin, admB, demoteP(3)); err != nil {
		t.Fatal(err)
	}

	// Второй вызов: C понижен последним — ErrLastLocalAdmin, откат.
	expectLockAcc(pool, admC)
	expectUpdateBase(
		pool,
		accRow(admC, "gamma", "local", "admin", []string{}),
		2, 3,
	)
	pool.ExpectQuery(countAdminsSQL).WillReturnRows(countRow(0))
	pool.ExpectRollback()

	if _, err := a.Update(ctx, pwAdmin, admC, demoteP(2)); !errors.Is(
		err,
		ErrLastLocalAdmin,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminUpdate_DisableRevokesCredentials: отключение local-учётки отзывает
// её сессии, API-токены и публичные ссылки (порядок — упорядоченные ожидания
// pgxmock), количества — в деталях аудита.
func TestAdminUpdate_DisableRevokesCredentials(t *testing.T) {
	a, pool := newAdmin(t)
	links := withLinksStub(a, nil)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(
			pwTarget,
			"target",
			"local",
			"editor",
			[]string{"publish_reports"},
		),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		[]string{"publish_reports"}, true, int64(5),
	).WillReturnRows(revRow(6))
	pool.ExpectExec(delAccGrpSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	// Сессии, токены и код отзываются перед публичными ссылками.
	pool.ExpectExec("update runs set state = 'cancelled'").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectRevokeAll(pool, pwTarget, 2, 1, 0)
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accViewRow(pwTarget, "target", "local",
			[]string{"publish_reports"}, true, 6),
	)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"target", "success",
		details{
			"disabled": map[string]any{"new": true, "old": false},
			"sessions": 2, "api_tokens": 1, "link_codes": 0,
			"public_links": 2,
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	p := AdminUpdate{
		ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
		Role: RoleEditor, Permissions: []string{"publish_reports"},
		Disabled: true,
	}

	out, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if !out.Disabled {
		t.Fatalf("out = %+v", out)
	}

	if links.calls != 1 || links.ids[0] != pwTarget {
		t.Fatalf("links = %d, %v", links.calls, links.ids)
	}
}

// TestAdminUpdate_EnableDoesNotRevoke: включение учётки (true→false)
// ничего не отзывает и отозванное не возвращает.
func TestAdminUpdate_EnableDoesNotRevoke(t *testing.T) {
	a, pool := newAdmin(t)
	links := withLinksStub(a, nil)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRowD(pwTarget, "target", "local", "editor",
			[]string{"publish_reports"}, true),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		[]string{"publish_reports"}, false, int64(5),
	).WillReturnRows(revRow(6))
	pool.ExpectExec(delAccGrpSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accViewRow(pwTarget, "target", "local",
			[]string{"publish_reports"}, false, 6),
	)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"target", "success",
		details{
			"disabled": map[string]any{"new": false, "old": true},
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	// Ожиданий отзыва (delSessSQL/revokeAllSQL) нет: лишний SQL уронит тест.
	p := AdminUpdate{
		ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
		Role: RoleEditor, Permissions: []string{"publish_reports"},
	}

	out, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if out.Disabled || links.calls != 0 {
		t.Fatalf("out = %+v, links = %d", out, links.calls)
	}
}

// TestAdminUpdate_LostPublishRevokesLinks: editor теряет publish_reports —
// публичные ссылки отзываются, сессии и токены не трогаются.
func TestAdminUpdate_LostPublishRevokesLinks(t *testing.T) {
	a, pool := newAdmin(t)
	links := withLinksStub(a, nil)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(
			pwTarget,
			"target",
			"local",
			"editor",
			[]string{"publish_reports"},
		),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		pgxmock.AnyArg(), false, int64(5),
	).WillReturnRows(revRow(6))
	pool.ExpectExec(delAccGrpSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accViewRow(pwTarget, "target", "local", []string{}, false, 6),
	)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"target", "success",
		details{
			"permissions": map[string]any{
				"new": []string{}, "old": []string{"publish_reports"},
			},
			"public_links": 2,
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	p := AdminUpdate{
		ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
		Role: RoleEditor,
	}

	out, err := a.Update(adminCtx(), pwAdmin, pwTarget, p)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if len(out.Permissions) != 0 {
		t.Fatalf("permissions = %v", out.Permissions)
	}

	if links.calls != 1 || links.ids[0] != pwTarget {
		t.Fatalf("links = %d, %v", links.calls, links.ids)
	}
}

// TestAdminUpdate_LostManageDeliveryKeepsLinks: снятие manage_delivery при
// сохранённом publish_reports не отзывает публичных ссылок.
func TestAdminUpdate_LostManageDeliveryKeepsLinks(t *testing.T) {
	a, pool := newAdmin(t)
	links := withLinksStub(a, nil)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "editor",
			[]string{"publish_reports", "manage_delivery"}),
	)
	pool.ExpectQuery(revSQL).
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(revRow(5))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(updAccSQL).WithArgs(
		pgID(pwTarget), "Иванов И И", "i@x.io", "editor",
		[]string{"publish_reports"}, false, int64(5),
	).WillReturnRows(revRow(6))
	pool.ExpectExec(delAccGrpSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgxmock.AnyArg()).
		WillReturnRows(groupRows())
	pool.ExpectQuery(getAccSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accViewRow(pwTarget, "target", "local",
			[]string{"publish_reports"}, false, 6),
	)
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.update", "account",
		"target", "success",
		details{
			"permissions": map[string]any{
				"new": []string{"publish_reports"},
				"old": []string{"publish_reports", "manage_delivery"},
			},
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	p := AdminUpdate{
		ExpectedRevision: 5, DisplayName: "Иванов И И", Email: "i@x.io",
		Role: RoleEditor, Permissions: []string{"publish_reports"},
	}

	if _, err := a.Update(adminCtx(), pwAdmin, pwTarget, p); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if links.calls != 0 {
		t.Fatalf("public links revoked %d times", links.calls)
	}
}

// TestAdminDelete_RevokesPublicLinks: перед удалением отзываются публичные
// ссылки учётки, количество — в деталях аудита (сессии и токены чистит каскад).
func TestAdminDelete_RevokesPublicLinks(t *testing.T) {
	a, pool := newAdmin(t)
	links := withLinksStub(a, nil)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "viewer", []string{}),
	)
	pool.ExpectExec("update runs set state").
		WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
	pool.ExpectExec(delAccSQL).WithArgs(pgID(pwTarget)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(pwAdmin), "admin", &testIP, "session", "account.delete", "account",
		"target", "success",
		details{
			"login": "target", "public_links": 2, "role": "viewer",
			"source": "local",
		}, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if err := a.Delete(adminCtx(), pwAdmin, pwTarget); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if links.calls != 1 || links.ids[0] != pwTarget {
		t.Fatalf("links = %d, %v", links.calls, links.ids)
	}
}

// TestAdminDelete_RevokeLinksBeforeDelete: отзыв ссылок выполняется до
// DELETE учётки — ошибка отзыва откатывает транзакцию, строка не удаляется.
func TestAdminDelete_RevokeLinksBeforeDelete(t *testing.T) {
	a, pool := newAdmin(t)

	errRevoke := errors.New("revoke failed")

	withLinksStub(a, errRevoke)

	expectLockAcc(pool, pwTarget)
	pool.ExpectQuery(getByIDSQL).WithArgs(pgxmock.AnyArg()).WillReturnRows(
		accRow(pwTarget, "target", "local", "viewer", []string{}),
	)
	pool.ExpectRollback()

	// Если бы учётка удалялась до отзыва, ошибка пришла бы не от заглушки.
	if err := a.Delete(adminCtx(), pwAdmin, pwTarget); !errors.Is(
		err,
		errRevoke,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminGet проверяет получение учётной записи администратором.
func TestAdminGet(t *testing.T) {
	a, pool := newAdmin(t)

	pool.ExpectQuery(getAccSQL).WithArgs(pgID(pwTarget)).WillReturnRows(
		pgxmock.NewRows(viewCols()).AddRow(
			pgID(pwTarget), "target", "Иванов И И", "i@x.io", "local", "admin",
			[]string{"publish_reports"}, false, true, 0, ts(time.Hour),
			ts(0), ts(0), int64(9), true,
		),
	)
	pool.ExpectQuery(accGrpsSQL).WithArgs(pgID(pwTarget)).
		WillReturnRows(groupRows(admG1, admG2))

	acc, err := a.Get(t.Context(), pwTarget)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if acc.Login != "target" || acc.Revision != 9 || !acc.Locked ||
		!acc.MustChangePassword || acc.Disabled || !acc.TelegramLinked {
		t.Fatalf("acc = %+v", acc)
	}

	if len(acc.Groups) != 2 || acc.Groups[0].Name != "group-0" ||
		acc.Groups[1].ID != admG2 {
		t.Fatalf("groups = %+v", acc.Groups)
	}
}

// TestAdminGet_NotFound проверяет ответ при чтении отсутствующей учётной записи.
func TestAdminGet_NotFound(t *testing.T) {
	a, pool := newAdmin(t)

	pool.ExpectQuery(getAccSQL).WithArgs(pgID(pwTarget)).
		WillReturnError(pgx.ErrNoRows)

	if _, err := a.Get(t.Context(), pwTarget); !errors.Is(
		err,
		models.ErrNotFound,
	) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestAdminList проверяет список учётных записей для администратора.
func TestAdminList(t *testing.T) {
	a, pool := newAdmin(t)

	pool.ExpectQuery(countAccSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
	).WillReturnRows(countRow(3))
	pool.ExpectQuery(listAccSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
	).WillReturnRows(
		pgxmock.NewRows(viewCols()).
			AddRow(
				pgID(pwTarget), "alpha", "Иванов И И", "i@x.io", "local",
				"admin", []string{}, false, false, 0,
				pgtype.Timestamptz{}, ts(0), ts(0), int64(1), false,
			).
			AddRow(
				pgID(admB), "beta", "Иванов И И", "i@x.io", "local",
				"admin", []string{}, false, false, 0,
				pgtype.Timestamptz{}, ts(0), ts(0), int64(2), true,
			),
	)
	pool.ExpectQuery("ListAccountGroupsForAccounts").
		WithArgs([]pgtype.UUID{pgID(pwTarget), pgID(admB)}).
		WillReturnRows(
			pgxmock.NewRows([]string{"account_id", "id", "name"}).
				AddRow(pgID(admB), pgID(admG1), "Group A").
				AddRow(pgID(admB), pgID(admG0), "Group Z"),
		)

	items, total, err := a.List(
		t.Context(),
		AdminListFilter{Limit: 2, Offset: 1},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if total != 3 || len(items) != 2 {
		t.Fatalf("total = %d, items = %d", total, len(items))
	}

	if items[0].Login != "alpha" || items[0].Revision != 1 ||
		items[0].TelegramLinked || len(items[0].Groups) != 0 ||
		items[1].Login != "beta" || !items[1].TelegramLinked ||
		!slices.Equal(items[1].Groups, []AccountGroup{
			{ID: admG1, Name: "Group A"}, {ID: admG0, Name: "Group Z"},
		}) {
		t.Fatalf("items = %+v", items)
	}
}
