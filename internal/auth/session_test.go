package auth

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы ниже задают SQL-операции создания и удаления сессий в тестах.
const (
	// lockSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	lockSQL = "from accounts where id"
	// delTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delTokSQL = "delete from sessions where token_hash"
	// delExpSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delExpSQL = "delete from sessions\\s+where account_id"
	// countSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	countSQL = "select count"
	// delOldSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	delOldSQL = "delete from sessions\\s+where id"
	// insertSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	insertSQL = "insert into sessions"
	// sessionAcc — фиксированный идентификатор тестовой записи.
	sessionAcc = "ivanov"
)

// newSessions создаёт хранилище сессий с заглушкой PostgreSQL и фиксированным временем.
func newSessions(t *testing.T) (*Sessions, pgxmock.PgxPoolIface) {
	t.Helper()

	pool, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(pool.Close)

	s := NewSessions(pool)

	s.now = func() time.Time { return testNow }

	return s, pool
}

// pgID преобразует UUID в валидный тип PostgreSQL для тестовых строк.
func pgID(
	id uuid.UUID,
) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// expectPrelude ожидает Begin и блокировку учётки.
func expectPrelude(pool pgxmock.PgxPoolIface, id uuid.UUID) {
	pool.ExpectBegin()
	pool.ExpectQuery(lockSQL).WithArgs(pgID(id)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgID(id)))
}

// expectCredentialPrelude блокирует учётку перед выпуском credentials.
func expectCredentialPrelude(pool pgxmock.PgxPoolIface, id uuid.UUID) {
	pool.ExpectBegin()
	pool.ExpectQuery("select source, role, disabled, ad_denied, ad_checked_at").
		WithArgs(pgID(id)).
		WillReturnRows(pgxmock.NewRows([]string{"source", "role", "disabled", "ad_denied", "ad_checked_at"}).
			AddRow(sourceLocal, RoleAdmin, false, false, pgtype.Timestamptz{}))
}

// expectCount настраивает подсчёт оставшихся сессий после удаления истёкших.
func expectCount(pool pgxmock.PgxPoolIface, id uuid.UUID, count int64) {
	pool.ExpectExec(delExpSQL).WithArgs(
		pgID(id), ts(-IdleTimeout), ts(-AbsoluteTimeout),
	).WillReturnResult(pgxmock.NewResult("DELETE", 0))
	pool.ExpectQuery(countSQL).WithArgs(pgID(id)).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(count))
}

// capture запоминает аргументы INSERT sessions.
type capture struct {
	// args — аргументы запросов, полученные тестовым совпадателем.
	args []any
}

// Match запоминает аргумент SQL-запроса, переданный заглушке.
func (c *capture) Match(v any) bool {
	c.args = append(c.args, v)

	return true
}

// expectInsert настраивает ожидание вставки сессии и захват её аргументов.
func expectInsert(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	hash, csrf, ua *capture,
) {
	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgID(id), hash, csrf, ts(0), ts(0), &testIP, ua,
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
}

// TestCreate проверяет создание пользовательской сессии.
func TestCreate(t *testing.T) {
	s, pool := newSessions(t)
	acc := Account{ID: uuid.New(), Login: sessionAcc}

	expectCredentialPrelude(pool, acc.ID)
	expectCount(pool, acc.ID, 3)

	var hash, csrfArg, ua capture

	expectInsert(pool, acc.ID, &hash, &csrfArg, &ua)
	pool.ExpectCommit()

	token, csrf, err := s.Create(t.Context(), acc, "", testIP, "Mozilla")
	if err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}

	if len(token) != 43 || len(csrf) != 43 || token == csrf {
		t.Fatalf("token=%q csrf=%q", token, csrf)
	}

	if !bytes.Equal(hash.args[0].([]byte), HashToken(token)) {
		t.Fatal("token_hash != sha256(token)")
	}

	if csrfArg.args[0] != csrf || ua.args[0] != "Mozilla" {
		t.Fatalf("csrf/ua args: %v %v", csrfArg.args, ua.args)
	}

	for _, a := range [][]any{hash.args, csrfArg.args, ua.args} {
		if a[0] == token {
			t.Fatal("open token reached the database")
		}
	}
}

// TestCreate_PresentedCookie проверяет замену предъявленной cookie при создании сессии.
func TestCreate_PresentedCookie(t *testing.T) {
	s, pool := newSessions(t)
	acc := Account{ID: uuid.New(), Login: sessionAcc}

	expectCredentialPrelude(pool, acc.ID)
	pool.ExpectExec(delTokSQL).WithArgs(HashToken("old"), pgID(acc.ID)).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectCount(pool, acc.ID, 0)
	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgID(acc.ID), pgxmock.AnyArg(), pgxmock.AnyArg(),
		ts(0), ts(0), &testIP, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if _, _, err := s.Create(t.Context(), acc, "old", testIP, ""); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCreate_EvictsOldest проверяет удаление старейшей сессии при достижении лимита.
func TestCreate_EvictsOldest(t *testing.T) {
	s, pool := newSessions(t)
	acc := Account{ID: uuid.New(), Login: sessionAcc}
	old := uuid.New()

	expectCredentialPrelude(pool, acc.ID)
	expectCount(pool, acc.ID, maxSessions)
	pool.ExpectQuery(delOldSQL).WithArgs(pgID(acc.ID)).
		WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(pgID(old)))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(
			acc.ID,
		), sessionAcc, &testIP, "session", "session.evict", "session",
		old.String(), "success", []byte(`{"reason":"session_limit"}`), "",
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgID(acc.ID), pgxmock.AnyArg(), pgxmock.AnyArg(),
		ts(0), ts(0), &testIP, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	if _, _, err := s.Create(t.Context(), acc, "", testIP, ""); err != nil {
		t.Fatal(err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCreate_UserAgentTruncated проверяет ограничение длины User-Agent в записи сессии.
func TestCreate_UserAgentTruncated(t *testing.T) {
	s, pool := newSessions(t)
	acc := Account{ID: uuid.New(), Login: sessionAcc}

	expectCredentialPrelude(pool, acc.ID)
	expectCount(pool, acc.ID, 0)

	var ua capture

	pool.ExpectExec(insertSQL).WithArgs(
		pgxmock.AnyArg(), pgID(acc.ID), pgxmock.AnyArg(), pgxmock.AnyArg(),
		ts(0), ts(0), pgxmock.AnyArg(), &ua,
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	// Невалидный IP — в БД уходит NULL.
	_, _, err := s.Create(
		t.Context(), acc, "", netip.Addr{}, strings.Repeat("я", 300),
	)
	if err != nil {
		t.Fatal(err)
	}

	got := ua.args[0].(string)
	if len(got) > maxUserAgent || !utf8.ValidString(got) || got == "" {
		t.Fatalf("user agent: len=%d valid=%v", len(got), utf8.ValidString(got))
	}
}
