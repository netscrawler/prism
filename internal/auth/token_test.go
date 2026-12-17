package auth

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"support_bot/internal/audit"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v4"
)

// Константы ниже задают SQL-операции API-токенов в тестах.
const (
	// getTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	getTokSQL = "from api_tokens t join accounts a"
	// touchTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	touchTokSQL = "update api_tokens"
	// rawToken — ранее выпущенный токен, который должен оставаться действующим.
	rawToken = "lk_secret"
)

// tokCols — определяет tok cols.
var tokCols = []string{
	"id", "account_id", "expires_at", "last_used_at", "revoked_at", "login",
	"display_name", "email", "source", "role", "permissions", "disabled",
	"must_change_password", "ad_denied", "ad_checked_at", "telegram_linked",
}

// expectTokenRow настраивает строку API-токена, возвращаемую заглушкой БД.
func expectTokenRow(
	pool pgxmock.PgxPoolIface,
	id uuid.UUID,
	expires time.Duration,
	last, revoked pgtype.Timestamptz,
	disabled bool,
) {
	pool.ExpectQuery(getTokSQL).WithArgs(HashToken(rawToken)).WillReturnRows(
		pgxmock.NewRows(tokCols).AddRow(
			pgID(id), pgID(id), ts(expires), last, revoked,
			"ivanov", "Ivanov", "i@x", "local", "editor",
			[]string{
				"publish_reports",
			}, disabled, false, false, pgtype.Timestamptz{}, false,
		),
	)
}

// TestLookupToken_Touch проверяет обновление времени использования API-токена.
func TestLookupToken_Touch(t *testing.T) {
	tests := []struct {
		// name — проверяемый случай обращения к токену.
		name string
		// last — время последнего использования токена.
		last pgtype.Timestamptz
		// touch — ожидается ли обновление времени использования.
		touch bool
	}{
		{"fresh", ts(-30 * time.Second), false},
		{"stale", ts(-2 * time.Minute), true},
		{"never used", pgtype.Timestamptz{}, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, pool := newSessions(t)
			id := uuid.New()

			expectTokenRow(
				pool,
				id,
				time.Hour,
				tc.last,
				pgtype.Timestamptz{},
				false,
			)

			if tc.touch {
				pool.ExpectExec(touchTokSQL).WithArgs(pgID(id), ts(0)).
					WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			}

			if _, ok, err := s.LookupToken(
				t.Context(),
				rawToken,
			); err != nil ||
				!ok {
				t.Fatalf("ok=%v err=%v", ok, err)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// Константы ниже задают SQL-операции API-токенов в тестах.
const (
	// countTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	countTokSQL = "select count\\(\\*\\) from api_tokens"
	// insertTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	insertTokSQL = "insert into api_tokens"
	// getOwnTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	getOwnTokSQL = "select id, revoked_at from api_tokens"
	// revokeTokSQL — фрагмент SQL-запроса, используемый тестовым ожиданием.
	revokeTokSQL = "update api_tokens set revoked_at"
)

// tokenCtx создаёт контекст с аутентифицированным пользователем для тестов токенов.
func tokenCtx(acc uuid.UUID) context.Context {
	return audit.WithActor(context.Background(), audit.Actor{
		ID: acc, Login: sessionAcc, IP: testIP, Method: audit.MethodSession,
	})
}

// TestCreateToken проверяет создание API-токена.
func TestCreateToken(t *testing.T) {
	s, pool := newSessions(t)
	acc := uuid.New()

	expectCredentialPrelude(pool, acc)
	pool.ExpectQuery(countTokSQL).WithArgs(pgID(acc), ts(0)).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(19)))

	var ins, details capture

	pool.ExpectExec(insertTokSQL).WithArgs(
		pgxmock.AnyArg(),
		pgID(acc), "ci", &ins, &ins, ts(0), ts(30*24*time.Hour),
	).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectExec(auditSQL).WithArgs(
		pgID(acc), sessionAcc, &testIP, "session", "token.create", "api_token",
		pgxmock.AnyArg(), "success", &details, "",
	).WillReturnResult(pgxmock.NewResult("INSERT", 1))
	pool.ExpectCommit()

	got, err := s.CreateToken(tokenCtx(acc), acc, "ci", 30)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(got.Token, tokenPrefix) || len(got.Token) != 47 ||
		got.Prefix != got.Token[:12] {
		t.Fatalf("token=%q prefix=%q", got.Token, got.Prefix)
	}

	// ins: hash, prefix (name/ids/timestamps сверены в WithArgs).
	if !bytes.Equal(ins.args[0].([]byte), HashToken(got.Token)) ||
		ins.args[1] != got.Prefix {
		t.Fatalf("insert args: %v", ins.args)
	}

	for _, a := range ins.args {
		if a == got.Token {
			t.Fatal("plain token passed to INSERT")
		}
	}

	if !strings.Contains(string(details.args[0].([]byte)), `"name":"ci"`) ||
		strings.Contains(string(details.args[0].([]byte)), got.Token) {
		t.Fatalf("audit details: %s", details.args[0])
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestCreateToken_Limit проверяет запрет создания токена сверх лимита.
func TestCreateToken_Limit(t *testing.T) {
	s, pool := newSessions(t)
	acc := uuid.New()

	expectCredentialPrelude(pool, acc)
	pool.ExpectQuery(countTokSQL).WithArgs(pgID(acc), ts(0)).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(int64(20)))
	pool.ExpectRollback()

	if _, err := s.CreateToken(
		tokenCtx(acc), acc, "ci", 30,
	); !errors.Is(err, ErrCredentialLimit) {
		t.Fatalf("err = %v", err)
	}

	if err := pool.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestRevokeToken проверяет отзыв API-токена.
func TestRevokeToken(t *testing.T) {
	acc, id := uuid.New(), uuid.New()
	cols := []string{"id", "revoked_at"}

	tests := []struct {
		// name — проверяемое состояние токена.
		name string
		// setup задаёт ожидаемые запросы к базе данных.
		setup func(pgxmock.PgxPoolIface)
		// want — ожидаемая доступность токена.
		want bool
	}{
		{"active", func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(getOwnTokSQL).WithArgs(pgID(id), pgID(acc)).
				WillReturnRows(pgxmock.NewRows(cols).
					AddRow(pgID(id), pgtype.Timestamptz{}))
			p.ExpectExec(revokeTokSQL).WithArgs(pgID(id), pgID(acc), ts(0)).
				WillReturnResult(pgxmock.NewResult("UPDATE", 1))
			p.ExpectExec(auditSQL).WithArgs(
				pgID(acc), sessionAcc, &testIP, "session", "token.revoke",
				"api_token", id.String(), "success", []byte("{}"), "",
			).WillReturnResult(pgxmock.NewResult("INSERT", 1))
			p.ExpectCommit()
		}, true},
		{"already revoked", func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(getOwnTokSQL).WithArgs(pgID(id), pgID(acc)).
				WillReturnRows(pgxmock.NewRows(cols).AddRow(pgID(id), ts(-time.Hour)))
			p.ExpectCommit()
		}, true},
		{"unknown", func(p pgxmock.PgxPoolIface) {
			p.ExpectBegin()
			p.ExpectQuery(getOwnTokSQL).WithArgs(pgID(id), pgID(acc)).
				WillReturnError(pgx.ErrNoRows)
			p.ExpectCommit()
		}, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, pool := newSessions(t)
			tc.setup(pool)

			got, err := s.RevokeToken(tokenCtx(acc), acc, id)
			if err != nil || got != tc.want {
				t.Fatalf("got=%v err=%v", got, err)
			}

			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
