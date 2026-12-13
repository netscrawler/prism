package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"support_bot/internal/auth"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Тестовые значения ниже задают данные учётной записи для проверок CLI.
const (
	// testPassword задаёт пароль тестовой учётной записи.
	testPassword = "correct horse battery"
)

// argFn адаптирует функцию проверки аргумента для заглушки БД.
type argFn func(any) bool

// Match проверяет аргумент SQL-запроса по переданной функции.
func (f argFn) Match(v any) bool { return f(v) }

// newUserPool создаёт заглушку пула PostgreSQL для тестов учётных записей.
func newUserPool(t *testing.T) pgxmock.PgxPoolIface {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	return pool
}

// expectInsertAccount задаёт ожидаемый запрос добавления учётной записи в заглушке БД.
func expectInsertAccount(pool pgxmock.PgxPoolIface) *pgxmock.ExpectedQuery {
	hashOK := argFn(func(v any) bool {
		h, ok := v.(*string)

		return ok && h != nil && strings.HasPrefix(*h, "$argon2id$") &&
			*h != testPassword
	})

	return pool.ExpectQuery("insert into accounts").WithArgs(
		pgxmock.AnyArg(),
		"admin", "Имя", "a@b.c", "local", "admin", hashOK,
		[]string{}, true,
	)
}

// TestCreateAccount проверяет создание учётной записи в транзакции.
func TestCreateAccount(t *testing.T) {
	pool := newUserPool(t)
	pool.ExpectBegin()
	expectInsertAccount(
		pool,
	).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(
		pgtype.UUID{Bytes: [16]byte{1}, Valid: true},
	))
	pool.ExpectExec("insert into audit_events").WithArgs(
		pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), "ctl",
		"account.create", "account", "admin", "success",
		argFn(func(v any) bool {
			b, _ := v.([]byte)

			return !strings.Contains(string(b), testPassword) &&
				!strings.Contains(string(b), "argon2")
		}),
		argFn(func(v any) bool {
			s, _ := v.(string)

			return s != ""
		}),
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	var out bytes.Buffer

	err := createAccount(
		t.Context(),
		pool,
		testPassword,
		&out,
		accountParams{
			Login: " Admin ",
			Role:  "admin",
			Name:  "Имя",
			Email: "a@b.c",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "account admin created") {
		t.Fatalf("out = %q", out.String())
	}

	if strings.Contains(out.String(), testPassword) {
		t.Fatal("password printed")
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCreateAccountDuplicate проверяет обработку повторного логина.
func TestCreateAccountDuplicate(t *testing.T) {
	pool := newUserPool(t)
	pool.ExpectBegin()
	expectInsertAccount(pool).WillReturnError(&pgconn.PgError{Code: "23505"})
	pool.ExpectRollback()

	err := createAccount(
		t.Context(),
		pool,
		testPassword,
		&bytes.Buffer{},
		accountParams{
			Login: "admin",
			Role:  "admin",
			Name:  "Имя",
			Email: "a@b.c",
		},
	)
	if err == nil ||
		!strings.Contains(err.Error(), `account "admin" already exists`) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCreateAccountInvalidInput проверяет отклонение неверных параметров учётной записи.
func TestCreateAccountInvalidInput(t *testing.T) {
	for name, tc := range map[string]struct {
		// p задаёт параметры учётной записи для тестового случая.
		p accountParams
		// pw задаёт пароль для тестового случая.
		pw string
		// is задаёт ожидаемую ошибку проверки.
		is error
	}{
		"short password": {accountParams{Login: "admin", Role: "admin"}, "short", auth.ErrPasswordTooShort},
		"bad login":      {accountParams{Login: "иван", Role: "admin"}, testPassword, nil},
		"bad role":       {accountParams{Login: "admin", Role: "root"}, testPassword, nil},
	} {
		t.Run(name, func(t *testing.T) {
			pool := newUserPool(
				t,
			) // без ожиданий: любое обращение к БД провалит тест

			err := createAccount(
				t.Context(),
				pool,
				tc.pw,
				&bytes.Buffer{},
				tc.p,
			)
			if err == nil || (tc.is != nil && !errors.Is(err, tc.is)) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// TestReadPasswordLine проверяет чтение пароля без завершающего перевода строки.
func TestReadPasswordLine(t *testing.T) {
	for in, want := range map[string]string{
		"pw\n":     "pw",
		"pw\r\n":   "pw",
		"  pw \n":  "  pw ",
		"pw":       "pw",
		"pw\nrest": "pw",
	} {
		got, err := readPasswordLine(strings.NewReader(in))
		if err != nil || got != want {
			t.Errorf("%q: got %q, %v; want %q", in, got, err, want)
		}
	}
}
