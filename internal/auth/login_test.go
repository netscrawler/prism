package auth

import (
	"errors"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы ниже задают SQL-операции проверки входа в тестах.
const (
	// testPW — пароль для сценариев входа.
	testPW = "correct horse battery"
	// selectSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	selectSQL = "from accounts where login"
	// failSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	failSQL = "update accounts set failed_logins"
	// okSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	okSQL = "update accounts set failed_logins = 0"
	// auditSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	auditSQL = "insert into audit_events"
)

// Значения ниже фиксируют пароль, время и IP для проверок входа.
var (
	// testHash — хеш тестового пароля для входа.
	testHash string
	// testNow — фиксированное время тестов.
	testNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	// testIP — IP-адрес попытки входа.
	testIP = netip.MustParseAddr("10.0.0.1")
)

// TestMain — подготавливает общий парольный хеш перед запуском тестов.
func TestMain(m *testing.M) {
	var err error

	if testHash, err = HashPassword(testPW); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

// acct описывает тестовую учётную запись и состояние попыток входа.
type acct struct {
	// id — идентификатор тестовой учётной записи.
	id uuid.UUID
	// failed — число неудачных попыток входа.
	failed int32
	// locked — время окончания блокировки входа.
	locked pgtype.Timestamptz
	// disabled — признак отключения учётной записи.
	disabled bool
	// source — источник тестовой учётной записи.
	source string
}

// newLogin создаёт сервис входа с заглушкой PostgreSQL и фиксированным временем.
func newLogin(t *testing.T) (*Login, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	l := NewLogin(pool)

	l.now = func() time.Time { return testNow }

	return l, pool
}

// expectSelect настраивает чтение учётной записи по логину в заглушке БД.
func (a acct) expectSelect(pool pgxmock.PgxPoolIface, login string) {
	hash := testHash
	pool.ExpectQuery(selectSQL).WithArgs(login).WillReturnRows(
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
			pgtype.UUID{Bytes: a.id, Valid: true}, login, "Ivan", "i@x.io",
			"admin", a.source, []string{}, &hash, true, a.failed, a.locked, a.disabled, false,
		),
	)
}

// expectAudit настраивает запись события аудита попытки входа.
func expectAudit(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	login, result string,
	details []byte,
) {
	pool.ExpectExec(auditSQL).WithArgs(
		pgtype.UUID{Bytes: id, Valid: id != uuid.Nil}, login, &testIP,
		"session", "auth.login", "account", login, result, details, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

// reason формирует JSON с причиной отказа входа.
func reason(r string) []byte { return []byte(`{"reason":"` + r + `"}`) }

// ts возвращает значение времени PostgreSQL относительно фиксированного тестового момента.
func ts(d time.Duration) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: testNow.Add(d), Valid: true}
}

// TestCheck_Denied проверяет отказ входа при недопустимой учётной записи.
func TestCheck_Denied(t *testing.T) {
	id := uuid.New()
	cases := []struct {
		// name — проверяемый сценарий отказа во входе.
		name string
		// login — логин в запросе на вход.
		login string
		// pw — пароль в запросе на вход.
		pw string
		// reason — ожидаемая причина отказа.
		reason string
		// acct — сохранённая учётная запись, если она существует.
		acct *acct
		// expect задаёт ожидаемые запросы к базе данных.
		expect func(pool pgxmock.PgxPoolIface)
	}{
		{name: "unknown", login: "nobody", pw: testPW, reason: "unknown_login"},
		{name: "bad chars", login: "иван", pw: testPW, reason: "unknown_login"},
		{
			name:   "bad password",
			login:  "ivanov",
			pw:     "wrong",
			reason: "bad_password",
			acct:   &acct{id: id, failed: 1, source: "local"},
			expect: func(p pgxmock.PgxPoolIface) {
				p.ExpectExec(failSQL).WithArgs(
					pgtype.UUID{
						Bytes: id,
						Valid: true,
					}, int32(2), pgtype.Timestamptz{},
				).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			},
		},
		{
			name:   "fifth failure locks",
			login:  "ivanov",
			pw:     "wrong",
			reason: "bad_password",
			acct:   &acct{id: id, failed: 4, source: "local"},
			expect: func(p pgxmock.PgxPoolIface) {
				p.ExpectExec(failSQL).WithArgs(
					pgtype.UUID{
						Bytes: id,
						Valid: true,
					}, int32(0), ts(lockDuration),
				).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			},
		},
		{
			name:   "stale counter",
			login:  "ivanov",
			pw:     "wrong",
			reason: "bad_password",
			acct: &acct{
				id:     id,
				failed: 4,
				source: "local",
				locked: ts(-time.Minute),
			},
			expect: func(p pgxmock.PgxPoolIface) {
				p.ExpectExec(failSQL).WithArgs(
					pgtype.UUID{
						Bytes: id,
						Valid: true,
					}, int32(1), pgtype.Timestamptz{},
				).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			},
		},
		{
			name:   "locked ignores right password",
			login:  "ivanov",
			pw:     testPW,
			reason: "locked",
			acct: &acct{
				id:     id,
				failed: 0,
				source: "local",
				locked: ts(10 * time.Minute),
			},
		},
		{
			name: "disabled", login: "ivanov", pw: testPW, reason: "disabled",
			acct: &acct{id: id, source: "local", disabled: true},
		},
		{
			name: "not local", login: "ivanov", pw: testPW, reason: "not_local",
			acct: &acct{id: id, source: "ldap"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l, pool := newLogin(t)
			login := NormalizeLogin(tc.login)
			actor := uuid.Nil

			pool.ExpectBegin()

			switch {
			case tc.acct != nil:
				actor = tc.acct.id
				tc.acct.expectSelect(pool, login)

			case ValidLogin(login):
				pool.ExpectQuery(selectSQL).
					WithArgs(login).
					WillReturnError(pgx.ErrNoRows)
			}

			if tc.expect != nil {
				tc.expect(pool)
			}

			expectAudit(pool, actor, login, "denied", reason(tc.reason))
			pool.ExpectCommit()

			_, err := l.Check(t.Context(), tc.login, tc.pw, testIP)
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("err = %v", err)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestCheck_Success проверяет успешный вход и запись события аудита.
func TestCheck_Success(t *testing.T) {
	l, pool := newLogin(t)
	id := uuid.New()

	pool.ExpectBegin()
	// Пробелы и регистр нормализуются; устаревшая блокировка не мешает.
	acct{id: id, failed: 3, source: "local", locked: ts(-time.Minute)}.
		expectSelect(pool, "ivanov")
	pool.ExpectExec(okSQL).WithArgs(
		pgtype.UUID{Bytes: id, Valid: true}, ts(0),
	).WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	expectAudit(pool, id, "ivanov", "success", []byte("{}"))
	pool.ExpectCommit()

	got, err := l.Check(t.Context(), " Ivanov ", testPW, testIP)
	if err != nil {
		t.Fatal(err)
	}

	if got.ID != id || got.Login != "ivanov" || got.Role != "admin" ||
		!got.MustChangePassword {
		t.Fatalf("account = %+v", got)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCheck_AuditErrorRollsBack проверяет откат входа при ошибке записи аудита.
func TestCheck_AuditErrorRollsBack(t *testing.T) {
	l, pool := newLogin(t)
	id := uuid.New()

	pool.ExpectBegin()
	acct{id: id, source: "local"}.expectSelect(pool, "ivanov")
	pool.ExpectExec(okSQL).WithArgs(pgtype.UUID{Bytes: id, Valid: true}, ts(0)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
		pgxmock.AnyArg(), pgxmock.AnyArg(),
	).WillReturnError(errors.New("boom"))
	pool.ExpectRollback()

	_, err := l.Check(t.Context(), "ivanov", testPW, testIP)
	if err == nil || errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestValidLogin проверяет допустимость имени для входа.
func TestValidLogin(t *testing.T) {
	for s, want := range map[string]bool{
		"ab": false, "abc": true, "a.b_c-1": true, "Abc": false,
		"иван": false, "a b": false,
	} {
		if ValidLogin(s) != want {
			t.Errorf("ValidLogin(%q) != %v", s, want)
		}
	}
}
